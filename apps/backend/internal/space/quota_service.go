package space

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/rs/zerolog/log"
)

const defaultQuotaUsageCacheTTL = 10 * time.Second
const UploadStagePrefix = ".cohesion-upload-"

var ErrCheckWriteQuota = errors.New("failed to evaluate space quota")

type cachedSpaceUsage struct {
	mu        sync.Mutex
	usage     committedSpaceUsage
	scannedAt time.Time
}

type committedSpaceUsage struct {
	fileBytes  int64
	trashBytes int64
}

func (u committedSpaceUsage) total() int64 {
	return u.fileBytes + u.trashBytes
}

type quotaReservation struct {
	spaceID    int64
	deltaBytes int64
	persisted  bool
}

type UploadReservationStore interface {
	SaveUploadReservation(ctx context.Context, id string, spaceID, deltaBytes int64) error
	DeleteUploadReservation(ctx context.Context, id string) error
}

type SpaceUsage struct {
	SpaceID    int64     `json:"spaceId"`
	SpaceName  string    `json:"spaceName"`
	UsedBytes  int64     `json:"usedBytes"`
	FileBytes  int64     `json:"fileBytes"`
	TrashBytes int64     `json:"trashBytes"`
	QuotaBytes *int64    `json:"quotaBytes,omitempty"`
	OverQuota  bool      `json:"overQuota"`
	ScannedAt  time.Time `json:"scannedAt"`
}

type QuotaExceededError struct {
	SpaceID    int64
	SpaceName  string
	UsedBytes  int64
	QuotaBytes int64
	DeltaBytes int64
}

func (e *QuotaExceededError) Error() string {
	return fmt.Sprintf("space quota exceeded (spaceId=%d, used=%d, quota=%d, delta=%d)", e.SpaceID, e.UsedBytes, e.QuotaBytes, e.DeltaBytes)
}

type QuotaService struct {
	spaceService *Service
	ttl          time.Duration

	mu               sync.RWMutex
	cache            sync.Map // space ID -> *cachedSpaceUsage
	publicationLocks sync.Map // space ID -> *sync.RWMutex
	reservations     map[string]quotaReservation
	reservedBySpace  map[int64]int64
	reservationStore UploadReservationStore
	uploadStages     sync.Map
}

func (s *QuotaService) SetUploadReservationStore(store UploadReservationStore) {
	s.reservationStore = store
}

func (s *QuotaService) TrackUploadStage(path string) {
	s.uploadStages.Store(path, struct{}{})
}

func (s *QuotaService) ForgetUploadStage(path string) {
	s.uploadStages.Delete(path)
}

func (s *QuotaService) IsUploadStage(path string) bool {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return false
	}
	_, ok := s.uploadStages.Load(absolute)
	return ok
}

func (s *QuotaService) isScannedUploadStage(root *os.Root, relative, name string) bool {
	if !strings.HasPrefix(name, UploadStagePrefix) {
		return false
	}
	if s.IsUploadStage(filepath.Join(root.Name(), relative)) {
		return true
	}
	// A case-insensitive filesystem can report a different spelling for a
	// stage's parent than the spelling supplied by the transfer client.
	var found bool
	s.uploadStages.Range(func(key, _ any) bool {
		path := key.(string)
		if filepath.Base(path) != name {
			return true
		}
		info, err := root.Lstat(relative)
		if err != nil {
			return false
		}
		stage, err := os.Lstat(path)
		found = err == nil && os.SameFile(info, stage)
		return !found
	})
	return found
}

// HasUploadStageWithin prevents moves of a live stage away from its recovery
// path, including moves into the trash.
func (s *QuotaService) HasUploadStageWithin(directory string) bool {
	if s == nil {
		return false
	}
	absolute, err := filepath.Abs(directory)
	if err != nil {
		return false
	}
	found := false
	var directoryInfo os.FileInfo
	var statErr error
	checkedIdentity := false
	s.uploadStages.Range(func(key, _ any) bool {
		stage := key.(string)
		relative, err := filepath.Rel(absolute, stage)
		if err == nil && relative != "." && filepath.IsLocal(relative) {
			found = true
			return false
		}
		// Case variants can spell the same directory differently in Rel.
		if !checkedIdentity {
			directoryInfo, statErr = os.Stat(absolute)
			checkedIdentity = true
		}
		if statErr == nil && directoryInfo.IsDir() {
			for parent := filepath.Dir(stage); ; parent = filepath.Dir(parent) {
				if info, err := os.Stat(parent); err == nil && os.SameFile(directoryInfo, info) {
					found = true
					return false
				}
				if filepath.Dir(parent) == parent {
					break
				}
			}
		}
		return true
	})
	return found
}

func NewQuotaService(spaceService *Service) *QuotaService {
	return &QuotaService{
		spaceService:    spaceService,
		ttl:             defaultQuotaUsageCacheTTL,
		reservations:    make(map[string]quotaReservation),
		reservedBySpace: make(map[int64]int64),
	}
}

func (s *QuotaService) GetSpaceUsage(ctx context.Context, spaceID int64) (*SpaceUsage, error) {
	lock := s.publicationLock(spaceID)
	lock.RLock()
	defer lock.RUnlock()
	return s.getSpaceUsage(ctx, spaceID)
}

func (s *QuotaService) getSpaceUsage(ctx context.Context, spaceID int64) (*SpaceUsage, error) {
	spaceData, err := s.spaceService.GetSpaceByID(ctx, spaceID)
	if err != nil {
		return nil, err
	}

	committed, scannedAt, err := s.getCommittedUsage(ctx, spaceData.ID, spaceData.SpacePath)
	if err != nil {
		return nil, err
	}

	return &SpaceUsage{
		SpaceID:    spaceData.ID,
		SpaceName:  spaceData.SpaceName,
		UsedBytes:  committed.total(),
		FileBytes:  committed.fileBytes,
		TrashBytes: committed.trashBytes,
		QuotaBytes: spaceData.QuotaBytes,
		OverQuota:  spaceData.QuotaBytes != nil && committed.total() > *spaceData.QuotaBytes,
		ScannedAt:  scannedAt,
	}, nil
}

func (s *QuotaService) EnsureCanWrite(ctx context.Context, spaceID int64, deltaBytes int64, reservationID string) error {
	lock := s.publicationLock(spaceID)
	lock.RLock()
	defer lock.RUnlock()
	return s.ensureCanWrite(ctx, spaceID, deltaBytes, reservationID)
}

func (s *QuotaService) ensureCanWrite(ctx context.Context, spaceID int64, deltaBytes int64, reservationID string) error {
	spaceData, err := s.spaceService.GetSpaceByID(ctx, spaceID)
	if err != nil {
		return err
	}
	if spaceData.QuotaBytes == nil || deltaBytes <= 0 {
		return nil
	}

	committed, _, err := s.getCommittedUsage(ctx, spaceID, spaceData.SpacePath)
	if err != nil {
		return err
	}
	usedBytes := committed.total()
	quota := *spaceData.QuotaBytes
	s.mu.RLock()
	reservedBytes := s.otherReservedBytesLocked(spaceID, reservationID)
	s.mu.RUnlock()
	if deltaBytes <= quota-usedBytes-reservedBytes {
		return nil
	}

	return &QuotaExceededError{
		SpaceID:    spaceID,
		SpaceName:  spaceData.SpaceName,
		UsedBytes:  usedBytes + reservedBytes,
		QuotaBytes: quota,
		DeltaBytes: deltaBytes,
	}
}

func (s *QuotaService) otherReservedBytesLocked(spaceID int64, reservationID string) int64 {
	reserved := s.reservedBySpace[spaceID]
	if own, ok := s.reservations[reservationID]; ok && own.spaceID == spaceID {
		reserved -= own.deltaBytes
	}
	return reserved
}

func (s *QuotaService) AcquireWriteReservation(ctx context.Context, spaceID int64, reservationID string, deltaBytes int64) (*SpaceUsage, error) {
	lock := s.publicationLock(spaceID)
	lock.RLock()
	defer lock.RUnlock()
	usage, err := s.getSpaceUsage(ctx, spaceID)
	if err != nil {
		return nil, err
	}
	if deltaBytes <= 0 || usage.QuotaBytes == nil {
		return usage, nil
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.reserveLocked(ctx, usage, reservationID, deltaBytes, true); err != nil {
		return nil, err
	}
	return usage, nil
}

// ReserveProtocolWrite resizes a non-resumable transfer's in-memory reservation.
// Recovery discards protocol stages, so only browser reservations need SQLite.
func (s *QuotaService) ReserveProtocolWrite(ctx context.Context, spaceID int64, reservationID string, deltaBytes int64) error {
	var sp *Space
	if deltaBytes > 0 {
		var err error
		sp, err = s.spaceService.GetSpaceByID(ctx, spaceID)
		if err != nil {
			return err
		}
	}
	lock := s.publicationLock(spaceID)
	lock.RLock()
	defer lock.RUnlock()
	if deltaBytes <= 0 || sp.QuotaBytes == nil {
		s.mu.Lock()
		defer s.mu.Unlock()
		if existing, ok := s.reservations[reservationID]; ok {
			s.releaseReservationLocked(reservationID, existing)
		}
		return nil
	}
	committed, _, err := s.getCommittedUsage(ctx, spaceID, sp.SpacePath)
	if err != nil {
		return err
	}
	usage := &SpaceUsage{SpaceID: sp.ID, SpaceName: sp.SpaceName, QuotaBytes: sp.QuotaBytes, UsedBytes: committed.total()}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.reserveLocked(ctx, usage, reservationID, deltaBytes, false)
}

func (s *QuotaService) reserveLocked(ctx context.Context, usage *SpaceUsage, reservationID string, deltaBytes int64, persist bool) error {
	spaceID, quota := usage.SpaceID, *usage.QuotaBytes

	reservedBytes := s.otherReservedBytesLocked(spaceID, reservationID)
	existing, alreadyReserved := s.reservations[reservationID]
	// Dropping bytes must succeed even if another actor has reduced the limit.
	if !persist && alreadyReserved && deltaBytes <= existing.deltaBytes {
		s.reservedBySpace[spaceID] = reservedBytes + deltaBytes
		s.reservations[reservationID] = quotaReservation{spaceID: spaceID, deltaBytes: deltaBytes}
		return nil
	}
	if deltaBytes > quota-usage.UsedBytes-reservedBytes {
		return &QuotaExceededError{
			SpaceID:    usage.SpaceID,
			SpaceName:  usage.SpaceName,
			UsedBytes:  usage.UsedBytes + reservedBytes,
			QuotaBytes: quota,
			DeltaBytes: deltaBytes,
		}
	}

	if persist && s.reservationStore != nil {
		if err := s.reservationStore.SaveUploadReservation(ctx, reservationID, spaceID, deltaBytes); err != nil {
			return fmt.Errorf("persist upload quota reservation: %w", err)
		}
	}
	if alreadyReserved {
		s.releaseReservationLocked(reservationID, existing)
	}
	s.reservations[reservationID] = quotaReservation{
		spaceID:    spaceID,
		deltaBytes: deltaBytes,
		persisted:  persist,
	}
	s.reservedBySpace[spaceID] = reservedBytes + deltaBytes

	return nil
}

func (s *QuotaService) publicationLock(spaceID int64) *sync.RWMutex {
	lock, _ := s.publicationLocks.LoadOrStore(spaceID, new(sync.RWMutex))
	return lock.(*sync.RWMutex)
}

// PublishWrite checks final growth and moves a reservation into committed usage
// while admissions for the same space are paused. Prepare the staged contents
// first and hold the space's write lock across destination validation and publication.
func (s *QuotaService) PublishWrite(ctx context.Context, spaceID, deltaBytes int64, reservationID string, publish func() error) error {
	if s == nil {
		return publish()
	}
	lock := s.publicationLock(spaceID)
	lock.Lock()
	defer lock.Unlock()
	if err := s.ensureCanWrite(ctx, spaceID, deltaBytes, reservationID); err != nil {
		return fmt.Errorf("%w: %w", ErrCheckWriteQuota, err)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	defer s.Invalidate(spaceID)
	if err := publish(); err != nil {
		return err
	}
	if reservationID != "" {
		s.ReleaseWriteReservation(reservationID)
	}
	return nil
}

func (s *QuotaService) ReleaseWriteReservation(reservationID string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	reservation, ok := s.reservations[reservationID]
	if !ok {
		return
	}
	if reservation.persisted && s.reservationStore != nil {
		if err := s.reservationStore.DeleteUploadReservation(context.Background(), reservationID); err != nil {
			log.Error().Err(err).Str("reservation_id", reservationID).Msg("failed to delete closed upload reservation")
		}
	}
	s.releaseReservationLocked(reservationID, reservation)
}

func (s *QuotaService) releaseReservationLocked(reservationID string, reservation quotaReservation) {
	delete(s.reservations, reservationID)

	nextReserved := s.reservedBySpace[reservation.spaceID] - reservation.deltaBytes
	if nextReserved > 0 {
		s.reservedBySpace[reservation.spaceID] = nextReserved
		return
	}
	delete(s.reservedBySpace, reservation.spaceID)
}

// RestoreWriteReservation restores a persisted reservation before the HTTP server starts.
func (s *QuotaService) RestoreWriteReservation(id string, spaceID, delta int64) {
	s.reservations[id] = quotaReservation{spaceID: spaceID, deltaBytes: delta, persisted: true}
	s.reservedBySpace[spaceID] += delta
}

func (s *QuotaService) ReservedBytes(spaceID int64) int64 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.reservedBySpace[spaceID]
}

func (s *QuotaService) Invalidate(spaceID int64) {
	s.cache.Delete(spaceID)
}

func (s *QuotaService) InvalidateMany(spaceIDs ...int64) {
	for _, spaceID := range spaceIDs {
		s.Invalidate(spaceID)
	}
}

func (s *QuotaService) getCommittedUsage(ctx context.Context, spaceID int64, spacePath string) (committedSpaceUsage, time.Time, error) {
	// An invalidation detaches this entry, so a slow scan cannot put stale
	// usage back into the cache after a writer has committed.
	entry, _ := s.cache.LoadOrStore(spaceID, new(cachedSpaceUsage))
	cached := entry.(*cachedSpaceUsage)
	cached.mu.Lock()
	defer cached.mu.Unlock()
	if time.Since(cached.scannedAt) <= s.ttl {
		return cached.usage, cached.scannedAt, nil
	}

	usage, err := s.scanSpaceUsage(ctx, spacePath)
	if err != nil {
		return committedSpaceUsage{}, time.Time{}, err
	}
	scannedAt := time.Now()

	cached.usage = usage
	cached.scannedAt = scannedAt

	return usage, scannedAt, nil
}

func (s *QuotaService) scanSpaceUsage(ctx context.Context, spacePath string) (committedSpaceUsage, error) {
	configuredRoot, err := filepath.Abs(spacePath)
	if err != nil {
		return committedSpaceUsage{}, err
	}
	root, err := os.OpenRoot(configuredRoot)
	if err != nil {
		return committedSpaceUsage{}, err
	}
	defer root.Close()
	var usage committedSpaceUsage
	err = fs.WalkDir(root.FS(), ".", func(currentPath string, entry os.DirEntry, walkErr error) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if walkErr != nil {
			if currentPath != "." && os.IsPermission(walkErr) {
				if entry != nil && entry.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			return walkErr
		}
		if entry == nil {
			return nil
		}
		relative := filepath.FromSlash(currentPath)
		if s.isScannedUploadStage(root, relative, entry.Name()) {
			if entry.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if entry.IsDir() {
			return nil
		}
		info, err := root.Lstat(relative)
		if err != nil {
			if os.IsPermission(err) {
				return nil
			}
			return err
		}
		topLevel, _, _ := strings.Cut(currentPath, "/")
		if strings.EqualFold(topLevel, TrashDirectoryName) {
			usage.trashBytes += info.Size()
		} else {
			usage.fileBytes += info.Size()
		}
		return nil
	})
	return usage, err
}
