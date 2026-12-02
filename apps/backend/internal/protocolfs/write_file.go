package protocolfs

import (
	"errors"
	"io"
	"math"
	"os"
)

// Only expose read and metadata operations from the stage. In particular,
// os.File.ReadFrom would bypass the quota checks during io.Copy.
type fileView interface {
	io.Reader
	io.ReaderAt
	Name() string
	Readdir(int) ([]os.FileInfo, error)
	Readdirnames(int) ([]string, error)
	Stat() (os.FileInfo, error)
	Sync() error
}

type WriteFile struct {
	fileView
	file       *os.File
	stage      *StagedWrite
	size       int64
	appendMode bool
	publish    bool
	closed     bool
}

func (f *WriteFile) Write(data []byte) (int, error) {
	f.stage.mu.Lock()
	defer f.stage.mu.Unlock()
	if err := f.checkWrite(); err != nil {
		return 0, err
	}
	offset, err := f.file.Seek(0, io.SeekCurrent)
	if err != nil {
		return 0, f.fail(err)
	}
	if f.appendMode {
		offset = f.size
	}
	n, err := f.writeAt(data, offset)
	if err == nil {
		_, err = f.file.Seek(offset+int64(n), io.SeekStart)
	}
	return n, f.fail(err)
}

func (f *WriteFile) WriteString(data string) (int, error) { return f.Write([]byte(data)) }

func (f *WriteFile) WriteAt(data []byte, offset int64) (int, error) {
	f.stage.mu.Lock()
	defer f.stage.mu.Unlock()
	if err := f.checkWrite(); err != nil {
		return 0, err
	}
	if f.appendMode {
		offset = f.size
	}
	return f.writeAt(data, offset)
}

func (f *WriteFile) writeAt(data []byte, offset int64) (int, error) {
	if offset < 0 || int64(len(data)) > math.MaxInt64-offset {
		return 0, f.fail(os.ErrInvalid)
	}
	if len(data) == 0 {
		return 0, nil
	}
	end := max(f.size, offset+int64(len(data)))
	if err := f.resize(end); err != nil {
		return 0, f.fail(err)
	}
	n, err := f.file.WriteAt(data, offset)
	f.stage.changed = true
	return n, f.fail(err)
}

func (f *WriteFile) Seek(offset int64, whence int) (int64, error) {
	f.stage.mu.Lock()
	defer f.stage.mu.Unlock()
	if err := f.checkWrite(); err != nil {
		return 0, err
	}
	position, err := f.file.Seek(offset, whence)
	return position, f.fail(err)
}

func (f *WriteFile) Truncate(size int64) error {
	f.stage.mu.Lock()
	defer f.stage.mu.Unlock()
	if err := f.checkWrite(); err != nil {
		return err
	}
	if size < 0 {
		return f.fail(os.ErrInvalid)
	}
	if err := f.resize(size); err != nil {
		return f.fail(err)
	}
	f.stage.changed = true
	return f.fail(f.file.Truncate(size))
}

func (f *WriteFile) resize(size int64) error {
	otherSize := f.stage.size - f.size
	if size > math.MaxInt64-otherSize {
		return os.ErrInvalid
	}
	total := otherSize + size
	if err := f.stage.reserve(total); err != nil {
		return err
	}
	f.stage.size, f.size = total, size
	return nil
}

func (f *WriteFile) checkWrite() error {
	if f.stage.failed != nil {
		return f.stage.failed
	}
	if f.closed {
		return os.ErrClosed
	}
	return f.fail(f.stage.ctx.Err())
}

func (f *WriteFile) TransferError(err error) {
	f.stage.mu.Lock()
	defer f.stage.mu.Unlock()
	f.fail(err)
}

func (f *WriteFile) fail(err error) error {
	if err != nil && f.stage.failed == nil {
		f.stage.failed = err
		if f.publish && !f.closed {
			f.closed = true
			f.file.Close()
			f.stage.Abort()
			f.stage.entry.record("file.upload", err)
		}
	}
	return err
}

func (f *WriteFile) Close() error {
	f.stage.mu.Lock()
	if f.closed {
		err := f.stage.failed
		f.stage.mu.Unlock()
		if err != nil {
			return err
		}
		return os.ErrClosed
	}
	f.closed = true
	var syncErr error
	if f.stage.failed == nil {
		syncErr = f.file.Sync()
	}
	f.fail(errors.Join(syncErr, f.file.Close()))
	err := f.stage.failed
	f.stage.mu.Unlock()
	if f.publish {
		err = f.stage.Finish()
		if err != nil || !f.stage.skipIfUnchanged || f.stage.changed {
			f.stage.entry.record("file.upload", err)
		}
	}
	return err
}
