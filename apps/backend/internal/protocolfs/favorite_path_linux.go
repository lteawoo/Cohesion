package protocolfs

import (
	"os"
	"strconv"
)

func favoriteHandlePath(f *os.File) string {
	name, _ := os.Readlink("/proc/self/fd/" + strconv.FormatUint(uint64(f.Fd()), 10))
	return name
}
