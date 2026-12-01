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

func checkStagingParent(parent uintptr) error {
	acl, err := darwinACL(int(parent))
	if err != nil || len(acl) == 0 {
		return err
	}
	const aceSize = 24
	if len(acl) < darwinFilesecSize || binary.NativeEndian.Uint32(acl) != darwinFilesecMagic {
		return errStagingACL
	}
	count := binary.NativeEndian.Uint32(acl[darwinACLEntryCount:])
	if count == darwinFilesecNoACL {
		return nil
	}
	if uint64(count)*aceSize != uint64(len(acl)-darwinFilesecSize) {
		return errStagingACL
	}

	// See kauth_ace and KAUTH_VNODE_* in <sys/kauth.h>.
	const (
		kindMask     = 0xf
		deny         = 2
		fileInherit  = 1 << 5
		dirInherit   = 1 << 6
		limitInherit = 1 << 7
		onlyInherit  = 1 << 8
		deleteEntry  = 1 << 4
		deleteChild  = 1 << 6
	)
	for offset := darwinFilesecSize; offset < len(acl); offset += aceSize {
		flags := binary.NativeEndian.Uint32(acl[offset+16:])
		rights := binary.NativeEndian.Uint32(acl[offset+20:])
		isDeny := flags&kindMask == deny
		if flags&dirInherit != 0 ||
			(flags&fileInherit != 0 && (flags&limitInherit != 0 || isDeny && rights&deleteEntry != 0)) ||
			(isDeny && flags&onlyInherit == 0 && rights&deleteChild != 0) {
			return errStagingACL
		}
	}
	return nil
}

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
