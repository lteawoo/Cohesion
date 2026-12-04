//go:build !linux && !darwin && !windows

package protocolfs

import "os"

func favoriteHandlePath(*os.File) string { return "" }
