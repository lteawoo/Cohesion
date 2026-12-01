package fsops

import (
	"os"
	"path/filepath"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

func TestRenameThroughDirectoriesKeepsWindowsStagedCollectionPrivate(t *testing.T) {
	parent, _ := metadataTestDirectories(t)
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	// The current user can create files. Other local users normally inherit
	// read rights, including data reads on files under this parent.
	setParentACL := func(readers string) {
		t.Helper()
		descriptor, err := windows.SecurityDescriptorFromString("D:P(A;OICI;FA;;;" +
			user.User.Sid.String() + ")(A;OICI;GR;;;" + readers + ")")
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
	}
	setParentACL("WD") // Everyone.
	mkTree := func(base string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Join(base, "nested"), 0700); err != nil {
			t.Fatal(err)
		}
		writeMetadataTestFile(t, filepath.Join(base, "nested"), "file", "payload")
	}
	direct := filepath.Join(parent.Name(), "direct")
	mkTree(direct)
	if err := MakePrivateStagingDir(parent, "stage"); err != nil {
		t.Fatal(err)
	}
	stage, err := os.Open(filepath.Join(parent.Name(), "stage"))
	if err != nil {
		t.Fatal(err)
	}
	defer stage.Close()
	payload := filepath.Join(stage.Name(), "payload")
	mkTree(payload)
	for _, path := range []string{stage.Name(), payload, filepath.Join(payload, "nested", "file")} {
		sd := testWindowsSecurity(t, path)
		acl, _, err := sd.DACL()
		if err != nil || acl == nil || acl.AceCount != 1 {
			t.Fatalf("private stage descriptor %s = %s, %v", path, sd.String(), err)
		}
		var ace *windows.ACCESS_ALLOWED_ACE
		if err := windows.GetAce(acl, 0, &ace); err != nil {
			t.Fatal(err)
		}
		sid := (*windows.SID)(unsafe.Pointer(&ace.SidStart))
		if ace.Header.AceType != windows.ACCESS_ALLOWED_ACE_TYPE || !sid.Equals(user.User.Sid) {
			t.Fatalf("private stage ACL on %s grants access beyond the current user: %s", path, sd.String())
		}
	}
	if err := RestoreCollectionInheritance(parent, "direct", stage, "payload"); err != nil {
		t.Fatalf("%v: expected %s, staged %s", err, testWindowsSecurity(t, direct), testWindowsSecurity(t, payload))
	}
	if err := RenameNoReplace(stage, "payload", parent, "published"); err != nil {
		t.Fatal(err)
	}
	checkInheritance := func() {
		t.Helper()
		for _, name := range []string{".", "nested", filepath.Join("nested", "file")} {
			expected := testWindowsSecurity(t, filepath.Join(direct, name)).String()
			actual := testWindowsSecurity(t, filepath.Join(parent.Name(), "published", name)).String()
			if expected == "" || actual != expected {
				t.Fatalf("published %s security = %s, want %s", name, actual, expected)
			}
		}
	}
	checkInheritance()
	previous := testWindowsSecurity(t, direct).String()
	setParentACL("AU") // Authenticated Users.
	if actual := testWindowsSecurity(t, direct).String(); actual == previous {
		t.Fatal("changing the parent ACL did not update the direct-created fixture")
	}
	checkInheritance()
}

func TestRenameThroughDirectoriesRestoresWindowsInheritedFileAccess(t *testing.T) {
	parent, _ := metadataTestDirectories(t)
	template := writeMetadataTestFile(t, parent.Name(), "direct", "")
	if err := MakePrivateStagingDir(parent, "stage"); err != nil {
		t.Fatal(err)
	}
	stage, err := os.Open(filepath.Join(parent.Name(), "stage"))
	if err != nil {
		t.Fatal(err)
	}
	defer stage.Close()
	payload := writeMetadataTestFile(t, stage.Name(), "payload", "new")
	if err := CopyNewFileMetadata(parent, "direct", stage, "payload"); err != nil {
		t.Fatalf("%v: expected %s, staged %s", err, testWindowsSecurity(t, template), testWindowsSecurity(t, payload))
	}
	if err := RenameNoReplace(stage, "payload", parent, "published"); err != nil {
		t.Fatal(err)
	}
	want := testWindowsSecurity(t, template).String()
	if actual := testWindowsSecurity(t, filepath.Join(parent.Name(), "published")).String(); actual != want {
		t.Fatalf("published security = %s, want %s", actual, want)
	}
}

func testWindowsSecurity(t *testing.T, path string) *windows.SECURITY_DESCRIPTOR {
	t.Helper()
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, accessSecurity)
	if err != nil {
		t.Fatal(err)
	}
	return sd
}
