package libraryindex

import (
	"fmt"
	"os"
	"syscall"
)

func fileVersion(info os.FileInfo) string {
	if st, ok := info.Sys().(*syscall.Win32FileAttributeData); ok {
		return fmt.Sprintf("%x:%x:%x", st.CreationTime.Nanoseconds(), info.Size(), info.ModTime().UnixNano())
	}
	return fmt.Sprintf("%x:%x", info.Size(), info.ModTime().UnixNano())
}
