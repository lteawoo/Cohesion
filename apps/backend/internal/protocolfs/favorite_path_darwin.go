package protocolfs

import (
	"os"
	"unsafe"

	"golang.org/x/sys/unix"
)

func favoriteHandlePath(f *os.File) string {
	var buf [unix.PathMax]byte
	_, _, errno := unix.Syscall(unix.SYS_FCNTL, f.Fd(), unix.F_GETPATH, uintptr(unsafe.Pointer(&buf[0])))
	if errno != 0 {
		return ""
	}
	return unix.ByteSliceToString(buf[:])
}
