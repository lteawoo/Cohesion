package fsops

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"syscall"
	"unsafe"

	"golang.org/x/sys/unix"
)

// Darwin stores the ACL separately from its extended attributes. These are
// attrlist and attrreference from <sys/attr.h>. The security value itself is
// opaque except for the special no-ACL value defined in <sys/kauth.h>.
type darwinAttrlist struct {
	bitmapCount                  uint16
	reserved                     uint16
	common, vol, dir, file, fork uint32
}

const (
	darwinExtendedSecurity = 0x00400000
	darwinReportFullSize   = 0x00000004
	darwinFilesecMagic     = 0x012cc16d
	darwinFilesecNoACL     = 0xffffffff
	darwinFilesecSize      = 44
	darwinACLEntryCount    = 36
	darwinAttrReference    = 8
)

func preservePlatformMetadata(source int, old *unix.Stat_t, staged int, next *unix.Stat_t) error {
	if old.Flags != next.Flags {
		// Flags such as compression, data vault and write protection cannot
		// be safely reconstructed on a file with different data.
		const copyable = unix.UF_HIDDEN | unix.UF_NODUMP
		if (old.Flags|next.Flags)&^uint32(copyable) != 0 {
			return fmt.Errorf("cannot preserve file flags: %w", errors.ErrUnsupported)
		}
		if err := unix.Fchflags(staged, int(old.Flags)); err != nil {
			return err
		}
	}
	want, err := darwinACL(source)
	if err != nil {
		return err
	}
	current, err := darwinACL(staged)
	if err != nil {
		return err
	}
	if bytes.Equal(want, current) {
		return nil
	}
	value := want
	if len(want) == 0 {
		value = make([]byte, darwinFilesecSize)
		binary.NativeEndian.PutUint32(value, darwinFilesecMagic)
		binary.NativeEndian.PutUint32(value[darwinACLEntryCount:], darwinFilesecNoACL)
	}
	buf := make([]byte, darwinAttrReference+len(value))
	binary.NativeEndian.PutUint32(buf, darwinAttrReference)
	binary.NativeEndian.PutUint32(buf[4:], uint32(len(value)))
	copy(buf[darwinAttrReference:], value)
	attrs := darwinAttrlist{bitmapCount: 5, common: darwinExtendedSecurity}
	_, _, errno := syscall.Syscall6(unix.SYS_FSETATTRLIST, uintptr(staged), uintptr(unsafe.Pointer(&attrs)), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), 0, 0)
	if errno != 0 {
		return errno
	}
	actual, err := darwinACL(staged)
	if err != nil {
		return err
	}
	if !bytes.Equal(want, actual) {
		return fmt.Errorf("file ACL could not be preserved: %w", errors.ErrUnsupported)
	}
	return nil
}

func darwinACL(fd int) ([]byte, error) {
	attrs := darwinAttrlist{bitmapCount: 5, common: darwinExtendedSecurity}
	var buf [8192]byte // ATTR_MAX_BUFFER in <sys/attr.h>
	_, _, errno := syscall.Syscall6(unix.SYS_FGETATTRLIST, uintptr(fd), uintptr(unsafe.Pointer(&attrs)), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), darwinReportFullSize, 0)
	if errno != 0 {
		return nil, errno
	}
	size := int(binary.NativeEndian.Uint32(buf[:]))
	offset := 4 + int(binary.NativeEndian.Uint32(buf[4:]))
	length := int(binary.NativeEndian.Uint32(buf[8:]))
	if size < 4+darwinAttrReference || size > len(buf) || offset < 4+darwinAttrReference || offset > size || length > size-offset {
		return nil, errors.ErrUnsupported
	}
	return buf[offset : offset+length], nil
}
