/*
 * 여러 개의 space가 있을 때, 각각의 Space를 위해 webdav.Handler를 생성하고 관리한다.
 * 파일 수정 시 충돌을 방지하는 wevdav LockSystem도 Space별로 관리한다.
 */
package webdav

import (
	"context"
	"crypto/rand"
	"net/http"
	"sync"

	"github.com/rs/zerolog/log"
	"golang.org/x/net/webdav"
	"taeu.kr/cohesion/internal/account"
	"taeu.kr/cohesion/internal/audit"
	"taeu.kr/cohesion/internal/protocolfs"
	"taeu.kr/cohesion/internal/space"
)

type Service struct {
	spaceService   *space.Service
	accountService *account.Service
	lockSystems    map[int64]webdav.LockSystem
	mu             sync.RWMutex
	rootHandler    http.Handler
	fs             *SpaceFS
}

func NewService(spaceService *space.Service, accountService *account.Service) *Service {
	rootFS := &SpaceFS{Spaces: protocolfs.Spaces{
		Service: spaceService, Accounts: accountService,
		Writes: protocolfs.NewWrites(space.NewQuotaService(spaceService), nil),
		Audit:  protocolfs.Audit{Protocol: "webdav"},
	}}
	svc := &Service{
		fs:             rootFS,
		spaceService:   spaceService,
		accountService: accountService,
		lockSystems:    make(map[int64]webdav.LockSystem),
		rootHandler: &webdav.Handler{
			Prefix:     "/dav",
			FileSystem: rootFS,
			LockSystem: webdav.NewMemLS(),
			Logger: func(r *http.Request, err error) {
				if err != nil {
					log.Error().Err(err).Msgf("WebDAV root error: %s %s", r.Method, r.URL.Path)
				}
			},
		},
	}
	if spaceService != nil {
		spaceService.OnDeleted(func(id int64) {
			svc.mu.Lock()
			delete(svc.lockSystems, id)
			svc.mu.Unlock()
		})
	}
	return svc
}

func (s *Service) SetIndex(index protocolfs.Index)    { s.fs.Index = index }
func (s *Service) SetTrash(trash *space.TrashService) { s.fs.Trash = trash }

func (s *Service) SetWrites(writes *protocolfs.Writes)      { s.fs.Writes = writes }
func (s *Service) SetAuditRecorder(recorder audit.Recorder) { s.fs.Audit.Recorder = recorder }
func (s *Service) Audit() protocolfs.Audit                  { return s.fs.Audit }

func (s *Service) GetRootHandler() http.Handler {
	return s.rootHandler
}

func (s *Service) GetSpaceByName(ctx context.Context, spaceName string) (*space.Space, error) {
	return s.spaceService.GetSpaceByName(ctx, spaceName)
}

func (s *Service) GetWebDAVHandler(ctx context.Context, spaceName string) (http.Handler, error) {

	spaceObj, ls, err := s.lookup(ctx, spaceName)
	if err != nil {
		return nil, err
	}

	// WebDAV 핸들러 생성
	fs := &SpaceFS{Spaces: s.fs.Spaces, scope: spaceObj.SpaceName}
	fs.ScopeID = spaceObj.ID
	handler := &webdav.Handler{
		Prefix:     "/dav",
		FileSystem: fs,
		LockSystem: scopedLocks{LockSystem: ls, name: spaceObj.SpaceName},
		Logger: func(r *http.Request, err error) {
			if err != nil {
				log.Error().Err(err).Msgf("WebDAV error: %s %s", r.Method, r.URL.Path)
			}
		},
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut || r.Method == "COPY" {
			serveStagedWrite(w, r, handler, fs)
			return
		}
		if r.Method == http.MethodDelete {
			r = r.WithContext(context.WithValue(r.Context(), trashDeleteKey, true))
		} else if r.Method == "MOVE" && r.Header.Get("Overwrite") == "T" {
			r = r.WithContext(context.WithValue(r.Context(), overwriteMoveKey, true))
		}
		handler.ServeHTTP(w, r)
	}), nil
}

func (s *Service) lookup(ctx context.Context, name string) (*space.Space, webdav.LockSystem, error) {
	s.mu.RLock()
	sp, err := s.GetSpaceByName(ctx, name)
	if err != nil {
		s.mu.RUnlock()
		return nil, nil, err
	}
	ls := s.lockSystems[sp.ID]
	s.mu.RUnlock()
	if ls != nil {
		return sp, ls, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	sp, err = s.GetSpaceByName(ctx, name)
	if err != nil {
		return nil, nil, err
	}
	ls = s.lockSystems[sp.ID]
	if ls == nil {
		ls = &tokenLocks{LockSystem: webdav.NewMemLS(), prefix: "opaquelocktoken:" + rand.Text() + "-"}
		s.lockSystems[sp.ID] = ls
	}
	return sp, ls, nil
}
