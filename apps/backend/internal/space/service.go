package space

import (
	"context"
	"fmt"
	"strings"
	"sync"
)

type Storer interface {
	GetAll(ctx context.Context) ([]*Space, error)
	GetByName(ctx context.Context, name string) (*Space, error)
	GetByID(ctx context.Context, id int64) (*Space, error)
	Create(ctx context.Context, req *CreateSpaceRequest) (*Space, error)
	Delete(ctx context.Context, id int64) error
}

type quotaUpdatable interface {
	UpdateQuota(ctx context.Context, id int64, quotaBytes *int64) (*Space, error)
}

type metadataUpdatable interface {
	Update(ctx context.Context, id int64, req *UpdateSpaceRequest) (*Space, error)
}

type Service struct {
	storageMu        sync.RWMutex
	downloadStorage  string
	internalStorage  []string
	store            Storer
	onDeleted        []func(int64)
	writeLocks       spaceLocks
	publicationLocks spaceLocks
	usageCache       sync.Map
}

// LockWrites serializes publication across browser and protocol writers.
// Acquiring two spaces in ID order also permits opposite-direction operations.
func (s *Service) LockWrites(sourceID, destinationID int64) func() {
	first, second := min(sourceID, destinationID), max(sourceID, destinationID)
	releaseFirst := s.writeLocks.acquire(first, false)
	if first == second {
		return releaseFirst
	}
	releaseSecond := s.writeLocks.acquire(second, false)
	return func() {
		releaseSecond()
		releaseFirst()
	}
}

func NewService(store Storer) *Service {
	return &Service{
		store: store,
	}
}

// 모든 Space 조회
func (s *Service) GetAllSpaces(ctx context.Context) ([]*Space, error) {
	return s.store.GetAll(ctx)
}

// 특정 이름의 Space 조회
func (s *Service) GetLocalSpaces(ctx context.Context) ([]*Space, error) {
	items, err := s.GetAllSpaces(ctx)
	if err != nil {
		return nil, err
	}
	local := make([]*Space, 0, len(items))
	for _, item := range items {
		if item.SourceKind == "" {
			local = append(local, item)
		}
	}
	return local, nil
}

func (s *Service) GetSpaceByName(ctx context.Context, name string) (*Space, error) {
	return s.store.GetByName(ctx, name)
}

// 특정 ID의 Space 조회
func (s *Service) GetSpaceByID(ctx context.Context, id int64) (*Space, error) {
	if id <= 0 {
		return nil, fmt.Errorf("invalid space id: %d", id)
	}
	return s.store.GetByID(ctx, id)
}

// CreateSpace는 새로운 Space를 생성합니다
func (s *Service) CreateSpace(ctx context.Context, req *CreateSpaceRequest) (*Space, error) {
	// 요청 데이터 검증
	if err := req.Validate(); err != nil {
		return nil, fmt.Errorf("validation failed: %w", err)
	}

	rootValidation, err := s.ValidateSpaceRoot(ctx, req.SpacePath)
	if err != nil {
		return nil, err
	}
	if !rootValidation.Valid {
		return nil, fmt.Errorf("validation failed: %w", NewSpaceRootValidationError(*rootValidation))
	}

	// 이름 중복 체크
	existingSpace, err := s.store.GetByName(ctx, req.SpaceName)
	if err == nil && existingSpace != nil {
		return nil, fmt.Errorf("space with name '%s' already exists", req.SpaceName)
	}

	// Store를 통해 생성
	createdSpace, err := s.store.Create(ctx, req)
	if err != nil {
		return nil, fmt.Errorf("failed to create space: %w", err)
	}

	return createdSpace, nil
}

func (s *Service) ValidateSpaceRoot(_ context.Context, path string) (*SpaceRootValidationResult, error) {
	req := &ValidateSpaceRootRequest{SpacePath: path}
	if err := req.Validate(); err != nil {
		return nil, fmt.Errorf("validation failed: %w", err)
	}

	result, err := ValidateSpaceRoot(path)
	if err != nil {
		return nil, fmt.Errorf("failed to validate space root: %w", err)
	}

	if result.Valid {
		overlap, err := s.OverlapsDownloadStorage(path)
		if err != nil {
			return nil, err
		}
		if overlap {
			return &SpaceRootValidationResult{
				Valid:   false,
				Code:    SpaceRootValidationCodeReservedStorageOverlap,
				Message: "The selected folder overlaps Cohesion's internal storage",
			}, nil
		}
	}
	return &result, nil
}

// OnDeleted registers a cleanup function during server initialization.
func (s *Service) OnDeleted(cleanup func(int64)) {
	s.onDeleted = append(s.onDeleted, cleanup)
}

// DeleteSpace는 Space를 삭제합니다
func (s *Service) DeleteSpace(ctx context.Context, id int64) error {
	if id <= 0 {
		return fmt.Errorf("invalid space id: %d", id)
	}

	release := s.publicationLocks.acquire(id, false)
	defer release()
	if err := s.store.Delete(ctx, id); err != nil {
		return fmt.Errorf("failed to delete space: %w", err)
	}
	s.usageCache.Delete(id)
	for _, cleanup := range s.onDeleted {
		cleanup(id)
	}

	return nil
}

// UpdateSpaceQuota는 Space 쿼터를 갱신합니다. nil이면 무제한으로 설정됩니다.
func (s *Service) UpdateSpaceQuota(ctx context.Context, id int64, quotaBytes *int64) (*Space, error) {
	if id <= 0 {
		return nil, fmt.Errorf("invalid space id: %d", id)
	}
	if quotaBytes != nil && *quotaBytes < 0 {
		return nil, fmt.Errorf("invalid quota bytes: %d", *quotaBytes)
	}

	updatable, ok := s.store.(quotaUpdatable)
	if !ok {
		return nil, fmt.Errorf("space store does not support quota updates")
	}

	unlock := s.LockWrites(id, id)
	defer unlock()
	updated, err := updatable.UpdateQuota(ctx, id, quotaBytes)
	if err != nil {
		return nil, fmt.Errorf("failed to update space quota: %w", err)
	}
	return updated, nil
}

// UpdateSpace는 Space 메타데이터를 갱신합니다.
func (s *Service) UpdateSpace(ctx context.Context, id int64, req *UpdateSpaceRequest) (*Space, error) {
	if id <= 0 {
		return nil, fmt.Errorf("invalid space id: %d", id)
	}
	if err := req.Validate(); err != nil {
		return nil, fmt.Errorf("validation failed: %w", err)
	}

	updatable, ok := s.store.(metadataUpdatable)
	if !ok {
		return nil, fmt.Errorf("space store does not support metadata updates")
	}

	existingSpace, err := s.store.GetByName(ctx, *req.SpaceName)
	switch {
	case err == nil && existingSpace != nil && existingSpace.ID != id:
		return nil, fmt.Errorf("space with name '%s' already exists", *req.SpaceName)
	case err != nil && !strings.Contains(err.Error(), "not found"):
		return nil, fmt.Errorf("failed to validate space name uniqueness: %w", err)
	}

	updated, err := updatable.Update(ctx, id, req)
	if err != nil {
		return nil, fmt.Errorf("failed to update space: %w", err)
	}
	return updated, nil
}
