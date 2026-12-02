/*
 * 여러 개의 space가 있을 때, 각각의 Space를 위해 webdav.Handler를 생성하고 관리한다.
 * 파일 수정 시 충돌을 방지하는 wevdav LockSystem도 Space별로 관리한다.
 */
package webdav

import (
	"context"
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
	lockSystems    map[string]webdav.LockSystem
	mu             sync.Mutex
	rootHandler    http.Handler
	fs             *SpaceFS
}

func NewService(spaceService *space.Service, accountService *account.Service) *Service {
	rootFS := &SpaceFS{Spaces: protocolfs.Spaces{
		Service: spaceService, Accounts: accountService,
		Writes: protocolfs.NewWrites(space.NewQuotaService(spaceService), nil),
		Audit:  protocolfs.Audit{Protocol: "webdav"},
	}}
	return &Service{
		fs:             rootFS,
		spaceService:   spaceService,
		accountService: accountService,
		lockSystems:    make(map[string]webdav.LockSystem),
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

	// 해당 이름의 Space 조회
	spaceObj, err := s.GetSpaceByName(ctx, spaceName)
	if err != nil {
		return nil, err
	}

	// LockSystem 가져오기
	ls := s.getLockSystem(spaceName)

	// WebDAV 핸들러 생성
	fs := &SpaceFS{Spaces: s.fs.Spaces, scope: spaceObj.SpaceName, scopeID: spaceObj.ID}
	handler := &webdav.Handler{
		Prefix:     "/dav",
		FileSystem: fs,
		LockSystem: ls,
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

/*
 * spaceName에 해당하는 LockSystem을 반환한다.
 * LockSystem이 존재하지 않으면 새로 생성하여 저장한 후 반환한다.
 */
func (s *Service) getLockSystem(spaceName string) webdav.LockSystem {
	s.mu.Lock()
	defer s.mu.Unlock()

	if ls, exists := s.lockSystems[spaceName]; exists {
		return ls
	}

	ls := webdav.NewMemLS()
	s.lockSystems[spaceName] = ls
	return ls
}
