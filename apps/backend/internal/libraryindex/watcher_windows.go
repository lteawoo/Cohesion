package libraryindex

import (
	"encoding/binary"
	"path/filepath"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Windows may reject a directory rename while any descendant directory has
// an outstanding change notification. ReadDirectoryChangesW can monitor the
// entire subtree with a single handle to the configured space root.
type subtreeWatches struct{ roots map[string]*subtreeWatch }

type subtreeWatch struct {
	stop windows.Handle
	done chan struct{}
}

func (w *catalogWatcher) watchDirectory(root, rel string) {
	if rel != "." {
		return
	}
	if w.roots == nil {
		w.roots = make(map[string]*subtreeWatch)
	}
	if current := w.roots[root]; current != nil {
		select {
		case <-current.done:
			windows.CloseHandle(current.stop)
			delete(w.roots, root)
		default:
			return
		}
	}
	name, err := windows.UTF16PtrFromString(root)
	if err != nil {
		w.faults.Store(root, true)
		return
	}
	h, err := windows.CreateFile(name, windows.FILE_LIST_DIRECTORY, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OVERLAPPED, 0)
	if err != nil {
		w.faults.Store(root, true)
		return
	}
	stop, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		w.faults.Store(root, true)
		windows.CloseHandle(h)
		return
	}
	watch := &subtreeWatch{stop: stop, done: make(chan struct{})}
	w.roots[root] = watch
	ready := make(chan struct{})
	go func() {
		defer close(watch.done)
		defer windows.CloseHandle(h)
		watch.read(h, ready, func(rel string) { w.changed(filepath.Join(root, rel)) })
		if result, err := windows.WaitForSingleObject(watch.stop, 0); err != nil || result != windows.WAIT_OBJECT_0 {
			w.faults.Store(root, true)
		}
	}()
	// Register the initial read before the scanner enumerates this subtree.
	<-ready
}

func (w *catalogWatcher) pruneSubtreeWatches(roots map[int64]string) {
	for p, watch := range w.roots {
		keep := false
		for _, root := range roots {
			if p == root {
				keep = true
				break
			}
		}
		if keep {
			continue
		}
		windows.SetEvent(watch.stop)
		<-watch.done
		windows.CloseHandle(watch.stop)
		delete(w.roots, p)
	}
}

func (w *subtreeWatch) read(handle windows.Handle, ready chan struct{}, changed func(string)) {
	event, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		close(ready)
		return
	}
	defer windows.CloseHandle(event)
	const mask = windows.FILE_NOTIFY_CHANGE_FILE_NAME | windows.FILE_NOTIFY_CHANGE_DIR_NAME | windows.FILE_NOTIFY_CHANGE_SIZE | windows.FILE_NOTIFY_CHANGE_LAST_WRITE | windows.FILE_NOTIFY_CHANGE_ATTRIBUTES
	// DWORD-aligned and below the 64 KiB limit for network volumes.
	var words [8192]uint32
	buf := unsafe.Slice((*byte)(unsafe.Pointer(&words[0])), len(words)*4)
	ov := windows.Overlapped{HEvent: event}
	var pin runtime.Pinner
	pin.Pin(&words[0])
	pin.Pin(&ov)
	defer pin.Unpin()
	for {
		err = windows.ReadDirectoryChanges(handle, &buf[0], uint32(len(buf)), true, mask, nil, &ov, 0)
		if ready != nil {
			close(ready)
			ready = nil
		}
		if err != nil && err != windows.ERROR_IO_PENDING {
			return
		}
		wait, waitErr := windows.WaitForMultipleObjects([]windows.Handle{w.stop, event}, false, windows.INFINITE)
		var n uint32
		if waitErr != nil || wait == windows.WAIT_OBJECT_0 {
			windows.CancelIoEx(handle, &ov)
			windows.GetOverlappedResult(handle, &ov, &n, true)
			return
		}
		err = windows.GetOverlappedResult(handle, &ov, &n, false)
		if err != nil && err != windows.ERROR_NOTIFY_ENUM_DIR {
			return
		}
		if n == 0 || !notifyPaths(buf[:n], changed) {
			changed(".") // Kernel buffer overflow. Reconcile this root.
		}
		windows.ResetEvent(event)
		ov = windows.Overlapped{HEvent: event}
	}
}

func notifyPaths(buf []byte, changed func(string)) bool {
	for len(buf) >= 12 {
		next := binary.LittleEndian.Uint32(buf)
		n := binary.LittleEndian.Uint32(buf[8:])
		if n == 0 || n%2 != 0 || n > uint32(len(buf)-12) {
			return false
		}
		chars := unsafe.Slice((*uint16)(unsafe.Pointer(&buf[12])), n/2)
		changed(windows.UTF16ToString(chars))
		if next == 0 {
			return true
		}
		if next%4 != 0 || next < 12+n || next >= uint32(len(buf)) {
			return false
		}
		buf = buf[next:]
	}
	return false
}
