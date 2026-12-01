package main

import (
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

type pacedReader struct {
	io.Reader
	start time.Time
	bytes int64
	rate  int64
}

func (r *pacedReader) Read(p []byte) (int, error) {
	n, err := r.Reader.Read(p)
	r.bytes += int64(n)
	if r.rate > 0 {
		elapsed := time.Duration(float64(r.bytes) / float64(r.rate) * float64(time.Second))
		time.Sleep(time.Until(r.start.Add(elapsed)))
	}
	return n, err
}

func run(address, keyPath, operation, path string, rate int64) error {
	keyData, err := os.ReadFile(keyPath)
	if err != nil {
		return err
	}
	key, err := ssh.ParsePrivateKey(keyData)
	if err != nil {
		return err
	}
	raw, err := net.DialTimeout("tcp", address, 10*time.Second)
	if err != nil {
		return err
	}
	defer raw.Close()
	if err := raw.SetDeadline(time.Now().Add(180 * time.Second)); err != nil {
		return err
	}
	conn, channels, requests, err := ssh.NewClientConn(raw, address, &ssh.ClientConfig{
		User:            "soak-writer",
		Auth:            []ssh.AuthMethod{ssh.Password(os.Getenv("TRANSFER_SOAK_PASSWORD"))},
		HostKeyCallback: ssh.FixedHostKey(key.PublicKey()),
	})
	if err != nil {
		return err
	}
	sshClient := ssh.NewClient(conn, channels, requests)
	defer sshClient.Close()
	client, err := sftp.NewClient(sshClient)
	if err != nil {
		return err
	}
	defer client.Close()

	if operation == "get" {
		file, err := client.Open(path)
		if err != nil {
			return err
		}
		defer file.Close()
		_, err = file.WriteTo(os.Stdout)
		return err
	}
	file, err := client.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC)
	if err != nil {
		return err
	}
	if _, err := file.ReadFrom(&pacedReader{Reader: os.Stdin, start: time.Now(), rate: rate}); err != nil {
		_ = file.Close()
		return err
	}
	if operation == "disconnect" || operation == "hold" {
		fmt.Println("staged bytes acknowledged")
		if operation == "hold" {
			// The driver stops this client after killing the server process.
			time.Sleep(180 * time.Second)
		}
		return raw.Close()
	}
	return file.Close()
}

func main() {
	if len(os.Args) != 6 {
		fmt.Fprintln(os.Stderr, "usage: sftp ADDRESS HOST_KEY get|put|disconnect|hold PATH BYTES_PER_SECOND")
		os.Exit(2)
	}
	rate, err := strconv.ParseInt(os.Args[5], 10, 64)
	if err == nil {
		err = run(os.Args[1], os.Args[2], os.Args[3], os.Args[4], rate)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
