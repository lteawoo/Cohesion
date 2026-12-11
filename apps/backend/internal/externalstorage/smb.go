package externalstorage

import (
	"context"
	"errors"
	"io/fs"
	"net"
	"os"
	"path"
	"strings"
	"time"

	smb "github.com/cloudsoda/go-smb2"
)

const smb3Dialect = 0x0311

func smbPart(part string) bool {
	return part != "" && part != "." && part != ".." && !strings.ContainsAny(part, "\x00\\/:")
}

func smbPath(value string) bool {
	if value == "" {
		return true
	}
	for part := range strings.SplitSeq(value, "/") {
		if !smbPart(part) {
			return false
		}
	}
	return true
}

func dialSMB(ctx context.Context, config Config) (*smb.Share, func(), error) {
	if strings.TrimSpace(config.Name) == "" || strings.TrimSpace(config.Host) == "" || strings.TrimSpace(config.Username) == "" ||
		config.Password == "" || !smbPart(config.Share) || strings.HasSuffix(config.Share, "$") ||
		strings.ContainsAny(config.Host, " /\\\x00") || (strings.Contains(config.Host, ":") && net.ParseIP(config.Host) == nil) {
		return nil, nil, ErrInvalid
	}

	connectCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	tcp, err := (&net.Dialer{}).DialContext(connectCtx, "tcp", net.JoinHostPort(config.Host, "445"))
	if err != nil {
		return nil, nil, ErrUnavailable
	}
	dialer := smb.Dialer{
		Negotiator: smb.Negotiator{RequireMessageSigning: true, SpecifiedDialect: smb3Dialect},
		Initiator:  &smb.NTLMInitiator{User: config.Username, Password: config.Password, Domain: config.Domain},
	}
	session, err := dialer.DialConn(connectCtx, tcp, config.Host)
	if err != nil {
		tcp.Close()
		return nil, nil, smbError(err, ErrAuth)
	}
	share, err := session.WithContext(connectCtx).Mount(config.Share)
	if err != nil {
		tcp.Close()
		return nil, nil, smbError(err, ErrUnavailable)
	}

	release := func() {
		closeCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		share.WithContext(closeCtx).Umount()
		session.WithContext(closeCtx).Logoff()
		tcp.Close()
	}
	return share.WithContext(ctx), release, nil
}

func smbError(err error, fallback error) error {
	if errors.Is(err, fs.ErrNotExist) {
		return fs.ErrNotExist
	}
	if errors.Is(err, fs.ErrPermission) {
		return fs.ErrPermission
	}
	var response *smb.ResponseError
	if errors.As(err, &response) {
		switch response.Code {
		case 0xc000006d, 0xc000006a, 0xc0000064:
			return ErrAuth
		case 0xc0000022, 0x8000002d:
			return fs.ErrPermission
		case 0xc0000034, 0xc000003a:
			return fs.ErrNotExist
		}
	}
	return fallback
}

func safeSMBInfo(info os.FileInfo) bool {
	if stat, ok := info.Sys().(*smb.FileStat); ok && stat.FileAttributes&0x400 != 0 {
		return false
	}
	return info.IsDir() || info.Mode().IsRegular()
}

func smbTarget(share *smb.Share, root, relative string) (string, error) {
	if !smbPath(root) || !smbPath(relative) {
		return "", ErrInvalid
	}
	target := path.Join(root, relative)
	if target == "" || target == "." {
		return "", nil
	}
	var parent string
	for part := range strings.SplitSeq(target, "/") {
		parent = path.Join(parent, part)
		info, err := share.Lstat(parent)
		if err != nil {
			return "", smbError(err, ErrUnavailable)
		}
		if !safeSMBInfo(info) {
			return "", fs.ErrPermission
		}
	}
	return target, nil
}

func listSMB(ctx context.Context, config Config, root, relative string) ([]Entry, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	share, release, err := dialSMB(ctx, config)
	if err != nil {
		return nil, err
	}
	defer release()
	target, err := smbTarget(share, root, relative)
	if err != nil {
		return nil, err
	}
	items, err := share.ReadDir(target)
	if err != nil {
		return nil, smbError(err, ErrUnavailable)
	}
	entries := make([]Entry, 0, len(items))
	for _, item := range items {
		if smbPart(item.Name()) && safeSMBInfo(item) {
			entries = append(entries, Entry{
				Name: item.Name(), Path: path.Join(relative, item.Name()), IsDir: item.IsDir(),
				Size: item.Size(), ModTime: item.ModTime(),
			})
		}
	}
	return entries, nil
}

type smbFile struct {
	*smb.File
	release func()
}

func (f smbFile) Close() error {
	err := f.File.Close()
	f.release()
	return err
}

func openSMB(ctx context.Context, config Config, root, relative string) (*ReadFile, error) {
	if relative == "" {
		return nil, ErrInvalid
	}
	share, release, err := dialSMB(ctx, config)
	if err != nil {
		return nil, err
	}
	target, err := smbTarget(share, root, relative)
	if err != nil {
		release()
		return nil, err
	}
	file, err := share.Open(target)
	if err != nil {
		release()
		return nil, smbError(err, ErrUnavailable)
	}
	opened := smbFile{File: file, release: release}
	info, err := file.Stat()
	if err != nil || !safeSMBInfo(info) || info.IsDir() {
		opened.Close()
		if err != nil {
			return nil, smbError(err, ErrUnavailable)
		}
		return nil, fs.ErrPermission
	}
	return &ReadFile{Entry: Entry{Name: path.Base(relative), Size: info.Size(), ModTime: info.ModTime()}, ReadCloser: opened}, nil
}
