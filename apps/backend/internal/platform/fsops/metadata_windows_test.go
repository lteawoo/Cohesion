package fsops

import (
	"errors"
	"os"
	"testing"

	"golang.org/x/sys/windows"
)

func TestRenameThroughDirectoriesPreservesWindowsDACL(t *testing.T) {
	source, staged := metadataTestDirectories(t)
	original := writeMetadataTestFile(t, source.Name(), "original", "old")
	writeMetadataTestFile(t, staged.Name(), "payload", "new")
	token := windows.GetCurrentProcessToken()
	user, err := token.GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	// Explicitly deny file data reads and retain metadata/delete access for
	// the current user. The default staged ACL allows reading its data.
	descriptor, err := windows.SecurityDescriptorFromString("D:P(D;;0x1;;;WD)(A;;FA;;;" + user.User.Sid.String() + ")")
	if err != nil {
		t.Fatal(err)
	}
	dacl, _, err := descriptor.DACL()
	if err != nil {
		t.Fatal(err)
	}
	if err := windows.SetNamedSecurityInfo(original, windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, dacl, nil); err != nil {
		t.Fatal(err)
	}
	if err := PreserveFileMetadata(source, "original", staged, "payload"); err != nil {
		t.Fatal(err)
	}
	if err := RenameReplace(staged, "payload", source, "original"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.ReadFile(original); !errors.Is(err, os.ErrPermission) {
		t.Fatalf("read with preserved DACL returned %v", err)
	}
}

func TestRenameThroughDirectoriesRejectsWindowsNamedStream(t *testing.T) {
	source, staged := metadataTestDirectories(t)
	original := writeMetadataTestFile(t, source.Name(), "original", "old")
	writeMetadataTestFile(t, staged.Name(), "payload", "new")
	stream := original + ":Zone.Identifier"
	if err := os.WriteFile(stream, []byte("[ZoneTransfer]\r\nZoneId=3\r\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := PreserveFileMetadata(source, "original", staged, "payload"); !errors.Is(err, errors.ErrUnsupported) {
		t.Fatalf("original with a named stream returned %v", err)
	}
	if _, err := os.Stat(stream); err != nil {
		t.Fatal(err)
	}
}

func TestRenameThroughDirectoriesChecksWindowsStagingInheritance(t *testing.T) {
	parent, _ := metadataTestDirectories(t)
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, acl string
		reject    bool
	}{
		{name: "ordinary inherited allow"},
		{name: "inherited deny", acl: "(D;CIIO;SD;;;WD)", reject: true},
		{name: "one-level inherited allow", acl: "(A;CINPIO;GR;;;WD)", reject: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			descriptor, err := windows.SecurityDescriptorFromString("D:P" + tc.acl + "(A;OICI;FA;;;" + user.User.Sid.String() + ")")
			if err != nil {
				t.Fatal(err)
			}
			dacl, _, err := descriptor.DACL()
			if err != nil {
				t.Fatal(err)
			}
			if err := windows.SetNamedSecurityInfo(parent.Name(), windows.SE_FILE_OBJECT,
				windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, dacl, nil); err != nil {
				t.Fatal(err)
			}
			err = CheckStagingParent(parent)
			if tc.reject && !errors.Is(err, errors.ErrUnsupported) || !tc.reject && err != nil {
				t.Fatalf("CheckStagingParent returned %v", err)
			}
		})
	}
}
