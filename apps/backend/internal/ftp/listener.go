package ftp

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"os"
	"sync"

	ftpserver "github.com/fclairamb/ftpserverlib"
	"taeu.kr/cohesion/internal/protocolfs"
)

// One instance owns the connections accepted by one generation of the listener.
type listenerDriver struct {
	spaces   protocolfs.Spaces
	listener net.Listener
	mu       sync.Mutex
	clients  map[uint32]ftpserver.ClientContext
	stopped  bool
}

func (d *listenerDriver) GetSettings() (*ftpserver.Settings, error) {
	return &ftpserver.Settings{
		Listener: d.listener, Banner: "Cohesion FTP",
		DefaultTransferType: ftpserver.TransferTypeBinary, ActiveTransferPortNon20: true,
		DisableSite: true, DisableMFMT: true,
	}, nil
}
func (d *listenerDriver) GetTLSConfig() (*tls.Config, error) { return nil, errors.ErrUnsupported }
func (d *listenerDriver) ClientConnected(c ftpserver.ClientContext) (string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.stopped {
		return "", net.ErrClosed
	}
	d.clients[c.ID()] = c
	return "Cohesion FTP", nil
}
func (d *listenerDriver) ClientDisconnected(c ftpserver.ClientContext) {
	if cancel, ok := c.Extra().(context.CancelFunc); ok {
		cancel()
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	delete(d.clients, c.ID())
}
func (d *listenerDriver) AuthUser(c ftpserver.ClientContext, user, password string) (ftpserver.ClientDriver, error) {
	ok, err := d.spaces.Accounts.Authenticate(context.Background(), user, password)
	d.spaces.Audit.Authentication(user, ok, err)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, os.ErrPermission
	}
	ctx, cancel := context.WithCancel(context.Background())
	if previous, ok := c.Extra().(context.CancelFunc); ok {
		previous()
	}
	c.SetExtra(cancel)
	return &spaceDriver{spaces: d.spaces, username: user, ctx: ctx}, nil
}
func (d *listenerDriver) closeClients() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.stopped = true
	for _, client := range d.clients {
		_ = client.Close()
	}
}
