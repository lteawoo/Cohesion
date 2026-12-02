package fsops

import (
	"errors"
	"os"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// fileRenameInformation matches the variable-length NT FILE_RENAME_INFORMATION.
type fileRenameInformation struct {
	ReplaceIfExists byte
	RootDirectory   windows.Handle
	FileNameLength  uint32
	FileName        [1]uint16
}

func renameEntry(src uintptr, from string, dst uintptr, to string, replace bool) error {
	fromName, err := windows.NewNTUnicodeString(from)
	if err != nil {
		return err
	}
	toName, err := windows.UTF16FromString(to)
	if err != nil {
		return err
	}
	toName = toName[:len(toName)-1]
	object := windows.OBJECT_ATTRIBUTES{RootDirectory: windows.Handle(src), ObjectName: fromName, Attributes: windows.OBJ_CASE_INSENSITIVE}
	object.Length = uint32(unsafe.Sizeof(object))
	var handle windows.Handle
	var status windows.IO_STATUS_BLOCK
	err = windows.NtCreateFile(&handle, windows.DELETE|windows.SYNCHRONIZE, &object, &status, nil, 0, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, windows.FILE_OPEN, windows.FILE_OPEN_REPARSE_POINT|windows.FILE_SYNCHRONOUS_IO_NONALERT, 0, 0)
	if err != nil {
		return windowsError(err)
	}
	defer windows.CloseHandle(handle)
	offset := unsafe.Offsetof(fileRenameInformation{}.FileName)
	size := int(offset) + len(toName)*2
	buffer := make([]byte, max(size, int(unsafe.Sizeof(fileRenameInformation{}))))
	info := (*fileRenameInformation)(unsafe.Pointer(&buffer[0]))
	if replace {
		info.ReplaceIfExists = 1
	}
	info.RootDirectory = windows.Handle(dst)
	info.FileNameLength = uint32(len(toName) * 2)
	copy(unsafe.Slice(&info.FileName[0], len(toName)), toName)
	err = windows.NtSetInformationFile(handle, &status, &buffer[0], uint32(size), windows.FileRenameInformation)
	if errors.Is(err, windows.STATUS_OBJECT_NAME_COLLISION) {
		return os.ErrExist
	}
	return windowsError(err)
}

func windowsError(err error) error {
	var status windows.NTStatus
	if errors.As(err, &status) {
		err = status.Errno()
	}
	if errors.Is(err, windows.ERROR_NOT_SAME_DEVICE) {
		return syscall.EXDEV
	}
	return err
}
