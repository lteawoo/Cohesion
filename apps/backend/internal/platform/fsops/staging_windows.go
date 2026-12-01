package fsops

import (
	"errors"
	"fmt"

	"golang.org/x/sys/windows"
)

func makePrivateStagingDir(parent uintptr, name string) error {
	flags, err := windowsVolumeFlags(windows.Handle(parent))
	if err != nil {
		return err
	}
	var security *windows.SECURITY_DESCRIPTOR
	if flags&windows.FILE_PERSISTENT_ACLS != 0 {
		user, err := windows.GetCurrentProcessToken().GetTokenUser()
		if err != nil {
			return err
		}
		// Apply a protected DACL during creation. The service's access is
		// inherited by every staged descendant, including files known to
		// another account that has the privilege to bypass traverse checks.
		security, err = windows.SecurityDescriptorFromString("D:P(A;OICI;FA;;;" + user.User.Sid.String() + ")")
		if err != nil {
			return err
		}
	}
	handle, err := openWindowsEntry(parent, name, windows.FILE_READ_ATTRIBUTES,
		windows.FILE_DIRECTORY_FILE, windows.FILE_CREATE, security)
	if err != nil {
		return err
	}
	return windows.CloseHandle(handle)
}

func restoreCollectionInheritance(parent uintptr, templateName string, stagedDir uintptr, stagedName string) error {
	flags, err := windowsVolumeFlags(windows.Handle(parent))
	if err != nil || flags&windows.FILE_PERSISTENT_ACLS == 0 {
		return err
	}
	template, err := openWindowsEntry(parent, templateName, windows.READ_CONTROL,
		windows.FILE_DIRECTORY_FILE, windows.FILE_OPEN, nil)
	if err != nil {
		return fmt.Errorf("open collection access template: %w", err)
	}
	defer windows.CloseHandle(template)
	target, err := openWindowsEntry(stagedDir, stagedName, windows.READ_CONTROL|windows.WRITE_DAC|windows.FILE_LIST_DIRECTORY|windows.FILE_READ_ATTRIBUTES,
		windows.FILE_DIRECTORY_FILE, windows.FILE_OPEN, nil)
	if err != nil {
		return fmt.Errorf("open staged collection access descriptor: %w", err)
	}
	defer windows.CloseHandle(target)

	expected, err := windows.GetSecurityInfo(template, windows.SE_FILE_OBJECT, accessSecurity)
	if err != nil {
		return fmt.Errorf("read collection access template: %w", err)
	}
	dacl, info, err := windowsDACL(expected)
	if err != nil {
		return err
	}
	// Updating the directory's DACL propagates its inheritable ACEs through
	// unprotected children. All staged children were created without any
	// explicit DACL and their data handles are already closed.
	if err := windows.SetSecurityInfo(target, windows.SE_FILE_OBJECT, protectDACL(info), nil, nil, dacl, nil); err != nil {
		return fmt.Errorf("apply collection access descriptor: %w", err)
	}
	if err := restoreDACLInheritanceFlag(target, expected, info); err != nil {
		return err
	}
	actual, err := windows.GetSecurityInfo(target, windows.SE_FILE_OBJECT, accessSecurity)
	if err != nil {
		return fmt.Errorf("verify collection access descriptor: %w", err)
	}
	if want := expected.String(); want == "" || want != actual.String() {
		return fmt.Errorf("collection access descriptor could not be preserved: %w", errors.ErrUnsupported)
	}
	return nil
}
