package fsops

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

const accessSecurity = windows.OWNER_SECURITY_INFORMATION | windows.GROUP_SECURITY_INFORMATION |
	windows.DACL_SECURITY_INFORMATION | windows.LABEL_SECURITY_INFORMATION |
	windows.ATTRIBUTE_SECURITY_INFORMATION | windows.SCOPE_SECURITY_INFORMATION

func preserveFileMetadata(sourceDir uintptr, sourceName string, stagedDir uintptr, stagedName string, requireWritable bool) error {
	const readMetadata = windows.READ_CONTROL | windows.FILE_READ_ATTRIBUTES | windows.FILE_READ_EA
	access := uint32(readMetadata)
	if requireWritable {
		access |= windows.FILE_WRITE_DATA
	}
	source, old, err := openMetadataFile(sourceDir, sourceName, access)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(source)
	staged, next, err := openMetadataFile(stagedDir, stagedName, readMetadata)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(staged)
	if old.VolumeSerialNumber == next.VolumeSerialNumber && old.FileIndexHigh == next.FileIndexHigh && old.FileIndexLow == next.FileIndexLow {
		return windows.ERROR_INVALID_PARAMETER
	}
	var volumeFlags uint32
	if err := windows.GetVolumeInformationByHandle(source, nil, 0, nil, nil, &volumeFlags, nil, 0); err != nil {
		return err
	}
	if err := checkWindowsFileMetadata(source, volumeFlags); err != nil {
		return err
	}
	if err := copyWindowsFileAttributes(stagedDir, stagedName, old, next); err != nil {
		return err
	}
	if volumeFlags&windows.FILE_PERSISTENT_ACLS != 0 {
		if err := preserveWindowsSecurity(source, staged, stagedDir, stagedName); err != nil {
			return err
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

func openMetadataFile(dir uintptr, name string, access uint32) (windows.Handle, windows.ByHandleFileInformation, error) {
	var info windows.ByHandleFileInformation
	entry, err := windows.NewNTUnicodeString(name)
	if err != nil {
		return 0, info, err
	}
	object := windows.OBJECT_ATTRIBUTES{RootDirectory: windows.Handle(dir), ObjectName: entry, Attributes: windows.OBJ_CASE_INSENSITIVE}
	object.Length = uint32(unsafe.Sizeof(object))
	var handle windows.Handle
	var status windows.IO_STATUS_BLOCK
	err = windows.NtCreateFile(&handle, access|windows.SYNCHRONIZE, &object, &status, nil, 0,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, windows.FILE_OPEN,
		windows.FILE_NON_DIRECTORY_FILE|windows.FILE_OPEN_REPARSE_POINT|windows.FILE_SYNCHRONOUS_IO_NONALERT, 0, 0)
	if err != nil {
		return 0, info, windowsError(err)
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

// NTFS can contain out-of-band metadata such as an Internet Zone Identifier.
// Reject replacement if it would discard any named stream or NT extended attribute.
func checkWindowsFileMetadata(file windows.Handle, volumeFlags uint32) error {
	if volumeFlags&windows.FILE_NAMED_STREAMS != 0 {
		var streams [4096]byte
		if err := windows.GetFileInformationByHandleEx(file, windows.FileStreamInfo, &streams[0], uint32(len(streams))); err != nil {
			return err
		}
		// FILE_STREAM_INFO has a 24-byte header followed by the UTF-16 name.
		// Only the standard unnamed stream (::$DATA) may be present.
		defaultStream := []byte{':', 0, ':', 0, '$', 0, 'D', 0, 'A', 0, 'T', 0, 'A', 0}
		if binary.LittleEndian.Uint32(streams[:]) != 0 ||
			binary.LittleEndian.Uint32(streams[4:]) != uint32(len(defaultStream)) ||
			!bytes.Equal(streams[24:24+len(defaultStream)], defaultStream) {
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
			return windowsError(windows.NTStatus(result))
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
	staged, _, err := openMetadataFile(dir, name, windows.FILE_WRITE_ATTRIBUTES)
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
		return err
	}
	want := old.String()
	if want == "" {
		return errors.ErrUnsupported
	}
	next, err := windows.GetSecurityInfo(staged, windows.SE_FILE_OBJECT, accessSecurity)
	if err != nil {
		return err
	}
	if want != next.String() {
		if err := setWindowsSecurity(dir, name, old, next); err != nil {
			return err
		}
		actual, err := windows.GetSecurityInfo(staged, windows.SE_FILE_OBJECT, accessSecurity)
		if err != nil {
			return err
		}
		if actual.String() != want {
			return fmt.Errorf("access descriptor could not be preserved: %w", errors.ErrUnsupported)
		}
	}
	latest, err := windows.GetSecurityInfo(source, windows.SE_FILE_OBJECT, accessSecurity)
	if err != nil {
		return err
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
	dacl, _, err := old.DACL()
	if err != nil {
		return err
	}
	control, _, err := old.Control()
	if err != nil {
		return err
	}
	security := windows.SECURITY_INFORMATION(windows.DACL_SECURITY_INFORMATION)
	if control&windows.SE_DACL_PROTECTED != 0 {
		security |= windows.PROTECTED_DACL_SECURITY_INFORMATION
	} else {
		security |= windows.UNPROTECTED_DACL_SECURITY_INFORMATION
	}
	access := uint32(windows.WRITE_DAC)
	if !owner.Equals(nextOwner) {
		access |= windows.WRITE_OWNER
		security |= windows.OWNER_SECURITY_INFORMATION
	}
	if !group.Equals(nextGroup) {
		access |= windows.WRITE_OWNER
		security |= windows.GROUP_SECURITY_INFORMATION
	}
	staged, _, err := openMetadataFile(dir, name, access)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(staged)
	return windows.SetSecurityInfo(staged, windows.SE_FILE_OBJECT, security, owner, group, dacl, nil)
}
