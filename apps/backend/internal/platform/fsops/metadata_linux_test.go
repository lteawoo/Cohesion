package fsops

import (
	"bytes"
	"encoding/binary"
	"testing"

	"golang.org/x/sys/unix"
)

func TestRenameThroughDirectoriesPreservesLinuxPOSIXACL(t *testing.T) {
	source, staged := metadataTestDirectories(t)
	original := writeMetadataTestFile(t, source.Name(), "original", "old")
	writeMetadataTestFile(t, staged.Name(), "payload", "new")
	// linux/posix_acl_xattr.h: version 2 followed by entries containing
	// tag, permissions, and ID. An explicit user entry makes this an
	// extended ACL that cannot be represented by the mode bits alone.
	var acl bytes.Buffer
	acl.Write(binary.LittleEndian.AppendUint32(nil, 2))
	for _, entry := range []struct {
		tag, perm uint16
		id        uint32
	}{
		{0x01, 6, ^uint32(0)}, // ACL_USER_OBJ
		{0x02, 4, 65534},      // ACL_USER
		{0x04, 4, ^uint32(0)}, // ACL_GROUP_OBJ
		{0x10, 4, ^uint32(0)}, // ACL_MASK
		{0x20, 0, ^uint32(0)}, // ACL_OTHER
	} {
		acl.Write(binary.LittleEndian.AppendUint16(nil, entry.tag))
		acl.Write(binary.LittleEndian.AppendUint16(nil, entry.perm))
		acl.Write(binary.LittleEndian.AppendUint32(nil, entry.id))
	}
	const name = "system.posix_acl_access"
	if err := unix.Setxattr(original, name, acl.Bytes(), 0); err != nil {
		t.Fatal(err)
	}
	if err := PreserveFileMetadata(source, "original", staged, "payload"); err != nil {
		t.Fatal(err)
	}
	if err := RenameReplace(staged, "payload", source, "original"); err != nil {
		t.Fatal(err)
	}
	actual := make([]byte, 256)
	if n, err := unix.Getxattr(original, name, actual); err != nil || !bytes.Equal(actual[:n], acl.Bytes()) {
		t.Fatalf("POSIX ACL = %x, %v", actual, err)
	}
}
