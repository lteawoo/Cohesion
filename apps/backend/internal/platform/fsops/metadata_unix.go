//go:build darwin || linux

package fsops

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"strings"

	"golang.org/x/sys/unix"
)

func preserveFileMetadata(sourceDir uintptr, sourceName string, stagedDir uintptr, stagedName string, requireWritable bool) error {
	source, old, err := openMetadataFile(sourceDir, sourceName, requireWritable)
	if err != nil {
		return err
	}
	defer unix.Close(source)
	staged, next, err := openMetadataFile(stagedDir, stagedName, true)
	if err != nil {
		return err
	}
	defer unix.Close(staged)
	if old.Dev == next.Dev && old.Ino == next.Ino {
		return unix.EINVAL
	}
	if old.Mode&(unix.S_ISUID|unix.S_ISGID) != 0 {
		return fmt.Errorf("cannot replace a set-ID file: %w", errors.ErrUnsupported)
	}
	if old.Uid != next.Uid || old.Gid != next.Gid {
		if err := unix.Fchown(staged, int(old.Uid), int(old.Gid)); err != nil {
			return err
		}
	}
	if err := unix.Fchmod(staged, uint32(old.Mode)&07777); err != nil {
		return err
	}
	if err := preserveExtendedAttributes(source, staged); err != nil {
		return err
	}
	if err := preservePlatformMetadata(source, &old, staged, &next); err != nil {
		return err
	}

	// An extended ACL can change the mode bits on Linux. The resulting
	// ownership and mode must match the source after all metadata is applied.
	var actual unix.Stat_t
	if err := unix.Fstat(staged, &actual); err != nil {
		return err
	}
	if actual.Uid != old.Uid || actual.Gid != old.Gid || actual.Mode != old.Mode {
		return fmt.Errorf("file ownership or mode could not be preserved: %w", errors.ErrUnsupported)
	}
	var latest unix.Stat_t
	if err := unix.Fstat(source, &latest); err != nil {
		return err
	}
	if latest.Ctim != old.Ctim || latest.Nlink != old.Nlink {
		return fmt.Errorf("original file changed while preserving metadata: %w", unix.EBUSY)
	}
	return unix.Fsync(staged)
}

func openMetadataFile(dir uintptr, name string, writable bool) (int, unix.Stat_t, error) {
	var before, info unix.Stat_t
	if err := unix.Fstatat(int(dir), name, &before, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		return -1, info, err
	}
	if before.Mode&unix.S_IFMT == unix.S_IFLNK {
		return -1, info, unix.ELOOP
	}
	if before.Mode&unix.S_IFMT != unix.S_IFREG {
		return -1, info, unix.EINVAL
	}
	const flags = unix.O_NOFOLLOW | unix.O_NONBLOCK | unix.O_CLOEXEC
	var fd int
	var err error
	if !writable {
		fd, err = unix.Openat(int(dir), name, flags|unix.O_RDONLY, 0)
	}
	// Write access works for an overwrite or a template with a read-denying ACL.
	if writable || errors.Is(err, unix.EACCES) {
		fd, err = unix.Openat(int(dir), name, flags|unix.O_WRONLY, 0)
	}
	if err != nil {
		return -1, info, err
	}
	if err = unix.Fstat(fd, &info); err == nil {
		switch {
		case info.Mode&unix.S_IFMT != unix.S_IFREG:
			err = unix.EINVAL
		case info.Dev != before.Dev || info.Ino != before.Ino:
			err = unix.EBUSY
		case info.Nlink != 1:
			err = fmt.Errorf("cannot replace a file with multiple links: %w", errors.ErrUnsupported)
		}
	}
	if err != nil {
		_ = unix.Close(fd)
		return -1, info, err
	}
	return fd, info, nil
}

func preserveExtendedAttributes(source, staged int) error {
	original, err := extendedAttributeNames(source)
	if err != nil {
		return err
	}
	replacement, err := extendedAttributeNames(staged)
	if err != nil {
		return err
	}
	for name := range replacement {
		if !original[name] {
			if err := unix.Fremovexattr(staged, name); err != nil {
				return fmt.Errorf("remove staged extended attribute %q: %w", name, err)
			}
		}
	}
	for name := range original {
		// These attributes confer capabilities or attest to the old bytes.
		switch name {
		case "security.capability", "security.ima", "security.evm":
			return fmt.Errorf("cannot preserve protected extended attribute %q: %w", name, errors.ErrUnsupported)
		}
		value, err := extendedAttribute(source, name)
		if err != nil {
			return fmt.Errorf("read original extended attribute %q: %w", name, err)
		}
		if replacement[name] {
			current, err := extendedAttribute(staged, name)
			if err != nil {
				return fmt.Errorf("read staged extended attribute %q: %w", name, err)
			}
			if bytes.Equal(current, value) {
				continue
			}
		}
		if err := unix.Fsetxattr(staged, name, value, 0); err != nil {
			return fmt.Errorf("set staged extended attribute %q: %w", name, err)
		}
		actual, err := extendedAttribute(staged, name)
		if err != nil || !bytes.Equal(actual, value) {
			return fmt.Errorf("extended attribute %q could not be preserved: %w", name, errors.ErrUnsupported)
		}
	}
	actual, err := extendedAttributeNames(staged)
	if err != nil {
		return err
	}
	if !maps.Equal(original, actual) {
		return fmt.Errorf("extended attribute names could not be preserved: %w", errors.ErrUnsupported)
	}
	return nil
}

func extendedAttributeNames(fd int) (map[string]bool, error) {
	data, err := readExtendedAttribute(func(buf []byte) (int, error) { return unix.Flistxattr(fd, buf) })
	if errors.Is(err, unix.ENOTSUP) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	names := make(map[string]bool)
	for name := range strings.SplitSeq(string(data), "\x00") {
		if name != "" {
			names[name] = true
		}
	}
	return names, nil
}

func extendedAttribute(fd int, name string) ([]byte, error) {
	return readExtendedAttribute(func(buf []byte) (int, error) { return unix.Fgetxattr(fd, name, buf) })
}

func readExtendedAttribute(read func([]byte) (int, error)) ([]byte, error) {
	n, err := read(nil)
	if err != nil {
		return nil, err
	}
	// APFS resource forks can exceed the usual extended attribute size.
	// Bound the allocation and fail before publishing an incomplete copy.
	if n > 16<<20 {
		return nil, errors.ErrUnsupported
	}
	buf := make([]byte, max(1, n))
	n, err = read(buf)
	if err != nil {
		return nil, err
	}
	return buf[:n], nil
}
