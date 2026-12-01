package ftp

import (
	"bufio"
	"bytes"
	"net"
	"strconv"
	"strings"
)

// The previous FTP runtime advertised RFC 1639's IPv4 LPRT command. Adapt that
// address notation to PORT so both commands use the same authentication, peer
// address checks, data socket and shutdown path in the current runtime.
type legacyPortListener struct{ net.Listener }

func (l legacyPortListener) Accept() (net.Conn, error) {
	conn, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	return &legacyPortConn{Conn: conn, input: bufio.NewReader(conn)}, nil
}

type legacyPortConn struct {
	net.Conn
	input   *bufio.Reader
	pending []byte
}

func (c *legacyPortConn) Read(buffer []byte) (int, error) {
	if len(buffer) == 0 {
		return 0, nil
	}
	if len(c.pending) == 0 {
		line, err := c.input.ReadSlice('\n')
		if err != nil {
			return 0, err
		}
		c.pending = asPortCommand(line)
	}
	n := copy(buffer, c.pending)
	c.pending = c.pending[n:]
	return n, nil
}
func asPortCommand(line []byte) []byte {
	if len(line) < 6 || !bytes.EqualFold(line[:5], []byte("LPRT ")) {
		return line
	}
	fields := strings.Split(strings.TrimSpace(string(line[5:])), ",")
	if len(fields) != 9 || fields[0] != "4" || fields[1] != "4" || fields[6] != "2" {
		return line
	}
	octets := []string{fields[2], fields[3], fields[4], fields[5], fields[7], fields[8]}
	for _, s := range octets {
		if _, err := strconv.ParseUint(s, 10, 8); err != nil {
			return line
		}
	}
	return []byte("PORT " + strings.Join(octets, ",") + "\r\n")
}
func (c *legacyPortConn) Write(p []byte) (int, error) {
	// ftpserverlib flushes each feature line individually.
	if bytes.Equal(p, []byte(" EPRT\r\n")) {
		if _, err := c.Conn.Write([]byte(" LPRT\r\n")); err != nil {
			return 0, err
		}
	}
	return c.Conn.Write(p)
}
