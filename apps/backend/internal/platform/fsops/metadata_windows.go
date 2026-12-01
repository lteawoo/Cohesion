package fsops

import (
	"errors"
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

const accessSecurity = windows.OWNER_SECURITY_INFORMATION | windows.GROUP_SECURITY_INFORMATION |
	windows.DACL_SECURITY_INFORMATION | windows.LABEL_SECURITY_INFORMATION |
	windows.ATTRIBUTE_SECURITY_INFORMATION | windows.SCOPE_SECURITY_INFORMATION

func checkStagingParent(parent uintptr) error {
	handle := windows.Handle(parent)
	volumeFlags, err := windowsVolumeFlags(handle)
	if err != nil {
		return err
	}
	if volumeFlags&windows.FILE_PERSISTENT_ACLS == 0 {
		return nil
	}
	descriptor, err := windows.GetSecurityInfo(handle, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return fmt.Errorf("read staging parent access rules: %w", err)
	}
	dacl, _, err := descriptor.DACL()
	if errors.Is(err, windows.ERROR_OBJECT_NOT_FOUND) {
		return nil
	}
	if err != nil || dacl == nil {
		return err
	}
	const inherited = windows.OBJECT_INHERIT_ACE | windows.CONTAINER_INHERIT_ACE
	const deleteChild = 0x0040 // FILE_DELETE_CHILD in winnt.h
	for index := uint32(0); index < uint32(dacl.AceCount); index++ {
		var ace *windows.ACCESS_ALLOWED_ACE
		if err := windows.GetAce(dacl, index, &ace); err != nil {
			return err
		}
		if ace.Header.AceFlags&inherited != 0 &&
			(ace.Header.AceFlags&windows.NO_PROPAGATE_INHERIT_ACE != 0 || ace.Header.AceType != windows.ACCESS_ALLOWED_ACE_TYPE) {
			return errStagingACL
		}
		if ace.Header.AceType == windows.ACCESS_DENIED_ACE_TYPE &&
			ace.Header.AceFlags&windows.INHERIT_ONLY_ACE == 0 && ace.Mask&deleteChild != 0 {
			return errStagingACL
		}
	}
	return nil
}

func preserveFileMetadata(sourceDir uintptr, sourceName string, stagedDir uintptr, stagedName string, requireWritable bool) error {
	const readMetadata = windows.READ_CONTROL | windows.FILE_READ_ATTRIBUTES | windows.FILE_READ_EA
	access := uint32(readMetadata)
	if requireWritable {
		access |= windows.FILE_WRITE_DATA
	}
	source, old, err := openMetadataFile(sourceDir, sourceName, access)
	if err != nil {
		return fmt.Errorf("open original file metadata: %w", err)
	}
	defer windows.CloseHandle(source)
	staged, next, err := openMetadataFile(stagedDir, stagedName, readMetadata)
	if err != nil {
		return fmt.Errorf("open staged file metadata: %w", err)
	}
	defer windows.CloseHandle(staged)
	if old.VolumeSerialNumber == next.VolumeSerialNumber && old.FileIndexHigh == next.FileIndexHigh && old.FileIndexLow == next.FileIndexLow {
		return windows.ERROR_INVALID_PARAMETER
	}
	volumeFlags, err := windowsVolumeFlags(source)
	if err != nil {
		return err
	}
	if err := checkWindowsFileMetadata(source, volumeFlags); err != nil {
		return err
	}
	if err := copyWindowsFileAttributes(stagedDir, stagedName, old, next); err != nil {
		return fmt.Errorf("copy original file attributes: %w", err)
	}
	if volumeFlags&windows.FILE_PERSISTENT_ACLS != 0 {
		if err := preserveWindowsSecurity(source, staged, stagedDir, stagedName); err != nil {
			return fmt.Errorf("copy original file access rules: %w", err)
		}
	}
	var latest windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(source, &latest); err != nil {
		return err
	}
	if latest.NumberOfLinks != old.NumberOfLinks || latest.FileAttributes != old.FileAttributes {
		return fmt.Errorf("original file changed while preserving metadata: %w", windows.ERROR_RETRY)
	}
	return nil
}

func windowsVolumeFlags(handle windows.Handle) (uint32, error) {
	var volumeName, filesystemName [windows.MAX_PATH + 1]uint16
	var serial, componentLength, flags uint32
	if err := windows.GetVolumeInformationByHandle(handle, &volumeName[0], uint32(len(volumeName)),
		&serial, &componentLength, &flags, &filesystemName[0], uint32(len(filesystemName))); err != nil {
		return 0, fmt.Errorf("query file volume capabilities: %w", err)
	}
	return flags, nil
}

func openMetadataFile(dir uintptr, name string, access uint32) (windows.Handle, windows.ByHandleFileInformation, error) {
	var info windows.ByHandleFileInformation
	handle, err := openWindowsEntry(dir, name, access, windows.FILE_NON_DIRECTORY_FILE, windows.FILE_OPEN, nil)
	if err != nil {
		return 0, info, err
	}
	if err = windows.GetFileInformationByHandle(handle, &info); err == nil {
		switch {
		case info.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0:
			err = windows.ERROR_INVALID_PARAMETER
		case info.NumberOfLinks != 1:
			err = fmt.Errorf("cannot replace a file with multiple links: %w", errors.ErrUnsupported)
		}
	}
	if err != nil {
		_ = windows.CloseHandle(handle)
		return 0, info, err
	}
	return handle, info, nil
}

func openWindowsEntry(dir uintptr, name string, access, options, disposition uint32, security *windows.SECURITY_DESCRIPTOR) (windows.Handle, error) {
	entry, err := windows.NewNTUnicodeString(name)
	if err != nil {
		return 0, err
	}
	object := windows.OBJECT_ATTRIBUTES{RootDirectory: windows.Handle(dir), ObjectName: entry,
		Attributes: windows.OBJ_CASE_INSENSITIVE, SecurityDescriptor: security}
	object.Length = uint32(unsafe.Sizeof(object))
	var handle windows.Handle
	var status windows.IO_STATUS_BLOCK
	err = windows.NtCreateFile(&handle, access|windows.SYNCHRONIZE, &object, &status, nil, 0,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, disposition,
		options|windows.FILE_OPEN_REPARSE_POINT|windows.FILE_SYNCHRONOUS_IO_NONALERT, 0, 0)
	if err != nil {
		return 0, windowsError(err)
	}
	return handle, nil
}

// NTFS can contain out-of-band metadata such as an Internet Zone Identifier.
// Reject replacement if it would discard any named stream or NT extended attribute.
func checkWindowsFileMetadata(file windows.Handle, volumeFlags uint32) error {
	if volumeFlags&windows.FILE_NAMED_STREAMS != 0 {
		// FILE_STREAM_INFO requires an aligned buffer, with the UTF-16
		// stream name starting directly after the 24-byte header.
		var streams struct {
			NextEntryOffset, StreamNameLength uint32
			StreamSize, StreamAllocationSize  int64
			StreamName                        [2048]uint16
		}
		err := windows.GetFileInformationByHandleEx(file, windows.FileStreamInfo, (*byte)(unsafe.Pointer(&streams)), uint32(unsafe.Sizeof(streams)))
		switch {
		case errors.Is(err, windows.ERROR_HANDLE_EOF):
			// An empty file can have no streams to enumerate.
		case err != nil:
			return fmt.Errorf("query file data streams: %w", err)
		case streams.NextEntryOffset != 0 || streams.StreamNameLength != 14 ||
			windows.UTF16ToString(streams.StreamName[:7]) != "::$DATA":
			return fmt.Errorf("cannot preserve alternate data streams: %w", errors.ErrUnsupported)
		}
	}
	if volumeFlags&windows.FILE_SUPPORTS_EXTENDED_ATTRIBUTES != 0 {
		const fileEaInformation = 7
		var status windows.IO_STATUS_BLOCK
		var eaSize uint32
		result, _, _ := ntQueryInformationFile.Call(uintptr(file), uintptr(unsafe.Pointer(&status)),
			uintptr(unsafe.Pointer(&eaSize)), unsafe.Sizeof(eaSize), fileEaInformation)
		if result != 0 {
			return fmt.Errorf("query NT extended attributes: %w", windowsError(windows.NTStatus(result)))
		}
		if eaSize != 0 {
			return fmt.Errorf("cannot preserve NT extended attributes: %w", errors.ErrUnsupported)
		}
	}
	return nil
}

var ntQueryInformationFile = windows.NewLazySystemDLL("ntdll.dll").NewProc("NtQueryInformationFile")

func copyWindowsFileAttributes(dir uintptr, name string, old, next windows.ByHandleFileInformation) error {
	const basic = windows.FILE_ATTRIBUTE_READONLY | windows.FILE_ATTRIBUTE_HIDDEN |
		windows.FILE_ATTRIBUTE_SYSTEM | windows.FILE_ATTRIBUTE_ARCHIVE | windows.FILE_ATTRIBUTE_NORMAL |
		windows.FILE_ATTRIBUTE_NOT_CONTENT_INDEXED
	if (old.FileAttributes|next.FileAttributes)&windows.FILE_ATTRIBUTE_ENCRYPTED != 0 ||
		(old.FileAttributes^next.FileAttributes)&^uint32(basic) != 0 {
		return fmt.Errorf("cannot preserve file attributes: %w", errors.ErrUnsupported)
	}
	if old.FileAttributes == next.FileAttributes && old.CreationTime == next.CreationTime {
		return nil
	}
	staged, _, err := openMetadataFile(dir, name, windows.FILE_READ_ATTRIBUTES|windows.FILE_WRITE_ATTRIBUTES)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(staged)
	// FILE_BASIC_INFO leaves times unchanged when their fields are zero.
	info := struct {
		CreationTime, LastAccessTime, LastWriteTime, ChangeTime int64
		Attributes, Reserved                                    uint32
	}{
		CreationTime: int64(old.CreationTime.HighDateTime)<<32 | int64(old.CreationTime.LowDateTime),
		Attributes:   old.FileAttributes & basic,
	}
	switch {
	case old.FileAttributes == next.FileAttributes:
		info.Attributes = 0
	case info.Attributes == 0:
		info.Attributes = windows.FILE_ATTRIBUTE_NORMAL
	}
	err = windows.SetFileInformationByHandle(staged, windows.FileBasicInfo, (*byte)(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info)))
	if err != nil {
		return err
	}
	var actual windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(staged, &actual); err != nil {
		return err
	}
	if actual.FileAttributes != old.FileAttributes || actual.CreationTime != old.CreationTime {
		return fmt.Errorf("file attributes could not be preserved: %w", errors.ErrUnsupported)
	}
	return nil
}

func preserveWindowsSecurity(source, staged windows.Handle, dir uintptr, name string) error {
	old, err := windows.GetSecurityInfo(source, windows.SE_FILE_OBJECT, accessSecurity)
	if err != nil {
		return fmt.Errorf("read original file security descriptor: %w", err)
	}
	want := old.String()
	if want == "" {
		return errors.ErrUnsupported
	}
	next, err := windows.GetSecurityInfo(staged, windows.SE_FILE_OBJECT, accessSecurity)
	if err != nil {
		return fmt.Errorf("read staged file security descriptor: %w", err)
	}
	if want != next.String() {
		if err := setWindowsSecurity(dir, name, old, next); err != nil {
			return err
		}
		actual, err := windows.GetSecurityInfo(staged, windows.SE_FILE_OBJECT, accessSecurity)
		if err != nil {
			return fmt.Errorf("verify staged file security descriptor: %w", err)
		}
		if actual.String() != want {
			return fmt.Errorf("access descriptor could not be preserved: %w", errors.ErrUnsupported)
		}
	}
	latest, err := windows.GetSecurityInfo(source, windows.SE_FILE_OBJECT, accessSecurity)
	if err != nil {
		return fmt.Errorf("recheck original file security descriptor: %w", err)
	}
	if latest.String() != want {
		return fmt.Errorf("original access descriptor changed: %w", windows.ERROR_RETRY)
	}
	return nil
}

func setWindowsSecurity(dir uintptr, name string, old, next *windows.SECURITY_DESCRIPTOR) error {
	owner, _, err := old.Owner()
	if err != nil {
		return err
	}
	group, _, err := old.Group()
	if err != nil {
		return err
	}
	nextOwner, _, err := next.Owner()
	if err != nil {
		return err
	}
	nextGroup, _, err := next.Group()
	if err != nil {
		return err
	}
	dacl, security, err := windowsDACL(old)
	if err != nil {
		return err
	}
	access := uint32(windows.READ_CONTROL | windows.WRITE_DAC | windows.FILE_READ_ATTRIBUTES)
	var setOwner, setGroup *windows.SID
	if !owner.Equals(nextOwner) {
		access |= windows.WRITE_OWNER
		security |= windows.OWNER_SECURITY_INFORMATION
		setOwner = owner
	}
	if !group.Equals(nextGroup) {
		access |= windows.WRITE_OWNER
		security |= windows.GROUP_SECURITY_INFORMATION
		setGroup = group
	}
	staged, _, err := openMetadataFile(dir, name, access)
	if err != nil {
		return fmt.Errorf("open staged file to apply security descriptor: %w", err)
	}
	defer windows.CloseHandle(staged)
	err = windows.SetSecurityInfo(staged, windows.SE_FILE_OBJECT, protectDACL(security), setOwner, setGroup, dacl, nil)
	if err != nil {
		return fmt.Errorf("apply staged file security descriptor: %w", err)
	}
	return restoreDACLInheritanceFlag(staged, old, security)
}

func protectDACL(security windows.SECURITY_INFORMATION) windows.SECURITY_INFORMATION {
	return security&^windows.UNPROTECTED_DACL_SECURITY_INFORMATION | windows.PROTECTED_DACL_SECURITY_INFORMATION
}

func restoreDACLInheritanceFlag(handle windows.Handle, expected *windows.SECURITY_DESCRIPTOR, security windows.SECURITY_INFORMATION) error {
	if security&windows.UNPROTECTED_DACL_SECURITY_INFORMATION == 0 {
		return nil
	}
	// SetSecurityInfo's automatic inheritance uses the private staging
	// parent. After applying the intended ACEs, use the handle-level
	// operation to retain them while restoring the original inheritance flag.
	control, _, err := expected.Control()
	if err != nil {
		return err
	}
	if control&windows.SE_DACL_AUTO_INHERITED != 0 {
		expected, err = expected.ToAbsolute()
		if err != nil {
			return err
		}
		// Windows retains AUTO_INHERITED after a direct update only when
		// asked to preserve the automatic inheritance model.
		const autoInherit = windows.SE_DACL_AUTO_INHERIT_REQ | windows.SE_DACL_AUTO_INHERITED
		if err := expected.SetControl(autoInherit, autoInherit); err != nil {
			return err
		}
	}
	if err := windows.SetKernelObjectSecurity(handle,
		windows.DACL_SECURITY_INFORMATION|windows.UNPROTECTED_DACL_SECURITY_INFORMATION, expected); err != nil {
		return fmt.Errorf("restore DACL inheritance flag: %w", err)
	}
	return nil
}

func windowsDACL(descriptor *windows.SECURITY_DESCRIPTOR) (*windows.ACL, windows.SECURITY_INFORMATION, error) {
	dacl, _, err := descriptor.DACL()
	if err != nil {
		return nil, 0, err
	}
	control, _, err := descriptor.Control()
	if err != nil {
		return nil, 0, err
	}
	security := windows.SECURITY_INFORMATION(windows.DACL_SECURITY_INFORMATION)
	if control&windows.SE_DACL_PROTECTED != 0 {
		security |= windows.PROTECTED_DACL_SECURITY_INFORMATION
	} else {
		security |= windows.UNPROTECTED_DACL_SECURITY_INFORMATION
	}
	return dacl, security, nil
}
