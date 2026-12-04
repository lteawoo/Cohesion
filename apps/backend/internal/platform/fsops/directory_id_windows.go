package fsops

import (
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
)

// DirectoryID returns a filesystem identity for a pinned directory.
func DirectoryID(dir *os.Root) (string, error) {
	f, err := dir.Open(".")
	if err != nil {
		return "", err
	}
	defer f.Close()
	return FileID(f)
}

// FileID identifies an opened file on its volume, including across renames.
func FileID(f *os.File) (string, error) {
	// FILE_ID_INFO includes the 128-bit ID needed on ReFS. Older volumes
	// and providers can still supply the NTFS-style file index below.
	// Windows requires FILE_ID_INFO to be aligned for its leading ULONGLONG.
	var id struct {
		Volume uint64
		File   [16]byte
	}
	fileID := unsafe.Slice((*byte)(unsafe.Pointer(&id)), int(unsafe.Sizeof(id)))
	handle := windows.Handle(f.Fd())
	if err := windows.GetFileInformationByHandleEx(handle, windows.FileIdInfo, &fileID[0], uint32(len(fileID))); err == nil {
		var empty [16]byte
		if id.File != empty {
			return hex.EncodeToString(fileID), nil
		}
	} else if !errors.Is(err, windows.ERROR_NOACCESS) && !errors.Is(err, windows.ERROR_INVALID_FUNCTION) && !errors.Is(err, windows.ERROR_NOT_SUPPORTED) && !errors.Is(err, windows.ERROR_INVALID_PARAMETER) && !errors.Is(err, windows.ERROR_CALL_NOT_IMPLEMENTED) {
		return "", err
	}
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(handle, &info); err != nil {
		return "", err
	}
	if info.FileIndexHigh == 0 && info.FileIndexLow == 0 {
		return "", os.ErrInvalid
	}
	return fmt.Sprintf("%x:%08x%08x", info.VolumeSerialNumber, info.FileIndexHigh, info.FileIndexLow), nil
}
