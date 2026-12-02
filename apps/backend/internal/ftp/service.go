package ftp

import (
	"errors"
	"fmt"
	"log/slog"
	"net"
	"strconv"
	"sync"

	ftpserver "github.com/fclairamb/ftpserverlib"
	"github.com/rs/zerolog/log"
	"taeu.kr/cohesion/internal/account"
	"taeu.kr/cohesion/internal/audit"
	"taeu.kr/cohesion/internal/protocolfs"
	"taeu.kr/cohesion/internal/space"
)

const defaultFTPPort = 2121

type Service struct {
	spaceService   *space.Service
	accountService *account.Service
	server         *ftpserver.FtpServer
	driver         *listenerDriver
	done           chan struct{}
	Index          protocolfs.Index
	Writes         *protocolfs.Writes
	Trash          *space.TrashService
	AuditRecorder  audit.Recorder
	enabled        bool
	port           int
	running        bool
	mu             sync.RWMutex
}

func NewService(spaceService *space.Service, accountService *account.Service, enabled bool, port int) *Service {
	if port <= 0 {
		port = defaultFTPPort
	}

	return &Service{
		spaceService:   spaceService,
		accountService: accountService,
		Writes:         protocolfs.NewWrites(space.NewQuotaService(spaceService), nil),
		enabled:        enabled,
		port:           port,
	}
}

func (s *Service) Start() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if !s.enabled {
		s.running = false
		return nil
	}
	if s.running {
		return nil
	}

	raw, err := net.Listen("tcp", net.JoinHostPort("0.0.0.0", strconv.Itoa(s.port)))
	if err != nil {
		return fmt.Errorf("failed to start ftp server on port %d: %w", s.port, err)
	}
	driver := &listenerDriver{
		listener: legacyPortListener{raw},
		spaces: protocolfs.Spaces{
			Service: s.spaceService, Accounts: s.accountService, Index: s.Index, Writes: s.Writes, Trash: s.Trash,
			Audit: protocolfs.Audit{Recorder: s.AuditRecorder, Protocol: "ftp"},
		},
		clients: make(map[uint32]ftpserver.ClientContext),
	}
	server := ftpserver.NewFtpServer(driver)
	server.Logger = slog.Default()
	if err := server.Listen(); err != nil {
		_ = raw.Close()
		return fmt.Errorf("failed to start ftp server on port %d: %w", s.port, err)
	}
	s.driver = driver
	s.server = server
	s.running = true
	done := make(chan struct{})
	s.done = done
	go func() {
		defer close(done)
		if err := server.Serve(); err != nil && !errors.Is(err, net.ErrClosed) {
			log.Error().Err(err).Msg("[FTP] listener stopped")
		}
	}()
	log.Info().Msgf("[FTP] server started on port %d", s.port)
	return nil
}

func (s *Service) Stop() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.server == nil {
		s.running = false
		return nil
	}

	if err := s.server.Stop(); err != nil {
		return err
	}
	<-s.done
	s.driver.closeClients()
	s.server = nil
	s.running = false
	log.Info().Msg("[FTP] server stopped")
	return nil
}

func (s *Service) Enabled() bool {
	return s.enabled
}

func (s *Service) Port() int {
	return s.port
}
