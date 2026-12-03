package protocolfs

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"io"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"sync"

	"github.com/rs/zerolog/log"
	"taeu.kr/cohesion/internal/platform/fsops"
	"taeu.kr/cohesion/internal/space"
)

const (
	UploadStagePrefix = space.UploadStagePrefix
	stagePayload      = "payload"
	stagePrevious     = "previous"
	stageTarget       = "target"
)

type stageStore interface {
	AddUploadStage(ctx context.Context, path string) error
	AbandonUploadStage(ctx context.Context, path string) error
	DeleteUploadStage(ctx context.Context, path string) error
}

// Writes shares the space quota and the crash recovery journal with HTTP.
type Writes struct {
	quota *space.QuotaService
	store stageStore
}

func NewWrites(quota *space.QuotaService, store stageStore) *Writes {
	return &Writes{quota: quota, store: store}
}

// StagedWrite owns a private, same-volume file or collection until publication.
type StagedWrite struct {
	ctx                  context.Context
	entry                *Entry
	dir                  *os.Root
	name                 string
	path                 string
	writes               *Writes
	initial              map[string]os.FileInfo
	baseSize             int64
	preserveFileMetadata bool
	topFileMode          *os.FileMode
	skipIfUnchanged      bool

	mu      sync.Mutex
	size    int64
	failed  error
	changed bool
}

func (e *Entry) Stage(ctx context.Context) (*StagedWrite, error) {
	if e.Name == "." {
		return nil, os.ErrPermission
	}
	writes := e.writes
	if writes == nil {
		writes = NewWrites(nil, nil)
	}
	parent, err := e.Dir.OpenRoot(".")
	if err != nil {
		return nil, err
	}
	entry := *e
	entry.Path = &Path{Dir: parent, Name: e.Name}

	unlock := e.service.LockWrites(e.Space.ID, e.Space.ID)
	defer unlock()
	if err := checkPinnedParent(&entry); err != nil {
		parent.Close()
		return nil, err
	}
	if err := checkStagingParent(parent); err != nil {
		parent.Close()
		return nil, err
	}
	initial, size, err := writes.snapshot(ctx, entry.Path)
	if err != nil {
		parent.Close()
		return nil, err
	}

	name := newStageName()
	stagePath, err := writes.register(ctx, parent, name)
	if err != nil {
		parent.Close()
		return nil, err
	}
	stage := &StagedWrite{ctx: ctx, entry: &entry, name: name, path: stagePath, writes: writes, initial: initial, baseSize: size}
	if err := makePrivateStage(parent, name); err != nil {
		writes.forget(stagePath)
		parent.Close()
		return nil, err
	}
	stage.dir, err = parent.OpenRoot(name)
	if err != nil {
		stage.discard()
		return nil, err
	}
	return stage, nil
}

func checkStagingParent(parent *os.Root) error {
	dir, err := parent.Open(".")
	if err != nil {
		return err
	}
	defer dir.Close()
	return fsops.CheckStagingParent(dir)
}

func makePrivateStage(parent *os.Root, name string) error {
	dir, err := parent.Open(".")
	if err != nil {
		return err
	}
	defer dir.Close()
	return fsops.MakePrivateStagingDir(dir, name)
}

func (s *StagedWrite) Original() os.FileInfo { return s.initial["."] }

func (s *StagedWrite) Mkdir(relative string, mode os.FileMode) error {
	// Owner access is needed while building a collection. The requested
	// permissions are applied after all descendants have been written.
	return s.dir.Mkdir(filepath.Join(stagePayload, relative), mode|0700)
}

func (s *StagedWrite) Chmod(relative string, mode os.FileMode) error {
	name := filepath.Join(stagePayload, relative)
	info, err := s.dir.Lstat(name)
	if err != nil {
		return err
	}
	// Remove temporary owner access without undoing the umask or default
	// ACL that applied at mkdir. Preserve any SGID inherited from the parent.
	created := info.Mode()
	return s.dir.Chmod(name, created.Perm()&mode.Perm()|created&os.ModeSetgid)
}

func (s *StagedWrite) Create(relative string, mode os.FileMode) (*WriteFile, error) {
	requestedMode := mode
	if relative == "." {
		mode = 0600
	}
	file, err := s.dir.OpenFile(filepath.Join(stagePayload, relative), os.O_RDWR|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return nil, err
	}
	if relative == "." {
		s.topFileMode = &requestedMode
	}
	return &WriteFile{fileView: file, file: file, stage: s}, nil
}

func newStageName() string {
	var random [24]byte
	rand.Read(random[:])
	return UploadStagePrefix + base64.RawURLEncoding.EncodeToString(random[:])
}

func (w *Writes) register(ctx context.Context, parent *os.Root, name string) (string, error) {
	path, err := filepath.Abs(filepath.Join(parent.Name(), name))
	if err != nil {
		return "", err
	}
	if w.store != nil {
		if err := w.store.AddUploadStage(ctx, path); err != nil {
			return "", err
		}
	}
	if w.quota != nil {
		w.quota.TrackUploadStage(path)
	}
	return path, nil
}

func (s *StagedWrite) reserve(size int64) error {
	if err := s.ctx.Err(); err != nil {
		return err
	}
	if s.writes.quota == nil {
		return nil
	}
	before, after := max(s.size-s.baseSize, 0), max(size-s.baseSize, 0)
	if before == after {
		return nil
	}
	return s.writes.quota.ReserveProtocolWrite(s.ctx, s.entry.Space.ID, s.name, after)
}

func (s *StagedWrite) Finish() error {
	defer s.discard()
	if s.failed != nil {
		return s.failed
	}
	if s.skipIfUnchanged && !s.changed {
		return nil
	}
	e := s.entry
	unlock := e.service.LockWrites(e.Space.ID, e.Space.ID)
	defer unlock()
	if err := s.ctx.Err(); err != nil {
		return err
	}
	if err := s.checkDestination(); err != nil {
		return err
	}
	if e.HasActiveWrite() {
		return fs.ErrExist
	}
	if err := s.preparePublicationMetadata(); err != nil {
		return err
	}
	if err := s.ctx.Err(); err != nil {
		return err
	}
	if err := s.writes.quota.PublishWrite(s.ctx, e.Space.ID, s.size-s.baseSize, s.name, s.publish); err != nil {
		return err
	}
	changed(e.index, e.Space.ID, e.relative)
	return nil
}

func (s *StagedWrite) publish() error {
	source := &Path{Dir: s.dir, Name: stagePayload}
	renameErr := source.rename(s.entry.Path, s.Original() != nil)
	if renameErr == nil || s.Original() == nil {
		return renameErr
	}
	payload, err := source.Stat()
	if err != nil || (!payload.IsDir() && !s.Original().IsDir()) {
		return renameErr
	}
	return s.replaceCollection(source)
}

func (s *StagedWrite) preparePublicationMetadata() error {
	restoreCollectionACL := s.topFileMode == nil && runtime.GOOS == "windows"
	if s.topFileMode == nil && !restoreCollectionACL {
		return nil
	}
	parent := s.entry.Dir
	sourceDir, err := parent.Open(".")
	if err != nil {
		return err
	}
	defer sourceDir.Close()
	stagedDir, err := s.dir.Open(".")
	if err != nil {
		return err
	}
	defer stagedDir.Close()
	if s.preserveFileMetadata {
		return fsops.PreserveFileMetadata(sourceDir, s.entry.Name, stagedDir, stagePayload)
	}
	// The empty sibling inherits the real parent's file permissions. Copy
	// those permissions to the private payload without moving the template
	// inode, which local users may already have opened.
	template := newStageName()
	path, err := s.writes.register(s.ctx, parent, template)
	if err != nil {
		return err
	}
	removeTemplate := func() { s.writes.finishCleanup(path, parent.Remove(template)) }
	if restoreCollectionACL {
		if err := parent.Mkdir(template, 0700); err != nil {
			s.writes.forget(path)
			return err
		}
		defer removeTemplate()
		return fsops.RestoreCollectionInheritance(sourceDir, template, stagedDir, stagePayload)
	}
	file, err := parent.OpenFile(template, os.O_WRONLY|os.O_CREATE|os.O_EXCL, *s.topFileMode)
	if err != nil {
		s.writes.forget(path)
		return err
	}
	defer removeTemplate()
	if err := file.Close(); err != nil {
		return err
	}
	return fsops.CopyNewFileMetadata(sourceDir, template, stagedDir, stagePayload)
}

func checkPinnedParent(e *Entry) error {
	current, err := Resolve(e.Space.SpacePath, e.relative)
	if err != nil {
		return err
	}
	defer current.Dir.Close()
	pinned, err := e.Dir.Stat(".")
	if err != nil {
		return err
	}
	parent, err := current.Dir.Stat(".")
	if err != nil {
		return err
	}
	if !os.SameFile(pinned, parent) {
		return fs.ErrExist
	}
	return nil
}

func (s *StagedWrite) checkDestination() error {
	if err := checkPinnedParent(s.entry); err != nil {
		return err
	}
	latest, _, err := s.writes.snapshot(s.ctx, s.entry.Path)
	if err != nil {
		return err
	}
	if len(s.initial) != len(latest) {
		return fs.ErrExist
	}
	for name, original := range s.initial {
		info := latest[name]
		if info == nil || !os.SameFile(original, info) || original.Mode() != info.Mode() ||
			(!original.IsDir() && (original.Size() != info.Size() || !original.ModTime().Equal(info.ModTime()))) {
			return fs.ErrExist
		}
	}
	return nil
}

func (w *Writes) snapshot(ctx context.Context, target *Path) (map[string]os.FileInfo, int64, error) {
	if err := ctx.Err(); err != nil {
		return nil, 0, err
	}
	info, err := target.Stat()
	if errors.Is(err, fs.ErrNotExist) {
		return nil, 0, nil
	}
	if err != nil {
		return nil, 0, err
	}
	entries := map[string]os.FileInfo{".": info}
	if !info.IsDir() {
		return entries, info.Size(), nil
	}
	root, err := target.Dir.OpenRoot(target.Name)
	if err != nil {
		return nil, 0, err
	}
	defer root.Close()
	var size int64
	err = fs.WalkDir(root.FS(), ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || name == "." {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if w.quota != nil && w.quota.IsUploadStage(filepath.Join(root.Name(), filepath.FromSlash(name))) {
			if entry.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		entries[name] = info
		if !entry.IsDir() {
			if size > math.MaxInt64-info.Size() {
				return fs.ErrInvalid
			}
			size += info.Size()
		}
		return nil
	})
	return entries, size, err
}

func (s *StagedWrite) Abort() { s.discard() }

func (s *StagedWrite) discard() {
	if s.dir != nil {
		s.dir.Close()
	}
	defer s.entry.Close()
	s.writes.finishCleanup(s.path, RecoverWriteStage(s.entry.Dir, s.name))
	if s.writes.quota != nil {
		s.writes.quota.ReleaseWriteReservation(s.name)
	}
}

func (w *Writes) finishCleanup(path string, err error) {
	if err == nil || errors.Is(err, fs.ErrNotExist) {
		w.forget(path)
		return
	}
	log.Warn().Err(err).Msg("could not discard protocol write stage")
	if w.store != nil {
		if err := w.store.AbandonUploadStage(context.Background(), path); err != nil {
			log.Warn().Err(err).Msg("could not mark protocol write stage for cleanup")
		}
	}
}

func (w *Writes) forget(path string) {
	if w.quota != nil {
		w.quota.ForgetUploadStage(path)
	}
	if w.store != nil {
		if err := w.store.DeleteUploadStage(context.Background(), path); err != nil {
			log.Warn().Err(err).Msg("could not delete protocol write stage record")
		}
	}
}

func (s *StagedWrite) replaceCollection(source *Path) error {
	target := s.entry.Path
	file, err := s.dir.OpenFile(stageTarget, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, err = file.WriteString(target.Name)
	if err == nil {
		err = file.Sync()
	}
	if err := errors.Join(err, file.Close()); err != nil {
		return err
	}
	previous := &Path{Dir: s.dir, Name: stagePrevious}
	if err := target.rename(previous, false); err != nil {
		return err
	}
	if err := s.ctx.Err(); err != nil {
		return errors.Join(err, previous.rename(target, false))
	}
	if err := source.rename(target, false); err != nil {
		return errors.Join(err, previous.rename(target, false))
	}
	return nil
}

// RecoverWriteStage rolls back a collection replacement interrupted between
// renames. A finished replacement has no remaining payload in its stage.
func RecoverWriteStage(parent *os.Root, name string) error {
	info, err := parent.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fs.ErrInvalid
	}
	dir, err := parent.OpenRoot(name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	err = recoverPrevious(dir, parent)
	if err == nil {
		err = allowStageRemoval(dir)
	}
	dir.Close()
	if err != nil {
		return err
	}
	return parent.RemoveAll(name)
}

func allowStageRemoval(stage *os.Root) error {
	// Source permissions may be read-only. The private copies can be made
	// writable before removing them, after any live backup has been restored.
	return fs.WalkDir(stage.FS(), ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || !entry.IsDir() {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if info.Mode().Perm()&0700 != 0700 {
			return stage.Chmod(filepath.FromSlash(name), info.Mode().Perm()|0700)
		}
		return nil
	})
}

func recoverPrevious(stage, parent *os.Root) error {
	if _, err := stage.Lstat(stagePrevious); errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	if _, err := stage.Lstat(stagePayload); errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	info, err := stage.Lstat(stageTarget)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fs.ErrInvalid
	}
	data, err := stage.ReadFile(stageTarget)
	if err != nil {
		return err
	}
	name := string(data)
	if !filepath.IsLocal(name) || filepath.Base(name) != name || name == "." || !Visible(name) {
		return fs.ErrInvalid
	}
	return (&Path{Dir: stage, Name: stagePrevious}).rename(&Path{Dir: parent, Name: name}, false)
}

// OpenWrite stages the existing bytes when an upload edits them in place.
func (e *Entry) OpenWrite(ctx context.Context, flags int, mode os.FileMode) (_ *WriteFile, result error) {
	defer func() {
		if result != nil {
			e.record("file.upload", result)
		}
	}()
	stage, err := e.Stage(ctx)
	if err != nil {
		return nil, err
	}
	file, err := stage.Open(flags, mode)
	if err != nil {
		stage.Abort()
		return nil, err
	}
	file.publish = true
	return file, nil
}

func (s *StagedWrite) Open(flags int, mode os.FileMode) (*WriteFile, error) {
	original := s.Original()
	if original == nil && flags&os.O_CREATE == 0 {
		return nil, fs.ErrNotExist
	}
	if original != nil {
		if flags&(os.O_CREATE|os.O_EXCL) == os.O_CREATE|os.O_EXCL {
			return nil, fs.ErrExist
		}
		if original.IsDir() {
			return nil, fs.ErrPermission
		}
		// The staged replacement must respect write access to the live file.
		file, err := s.entry.Open(flags&(os.O_WRONLY|os.O_RDWR), 0)
		if err != nil {
			return nil, err
		}
		file.Close()
		mode = original.Mode().Perm()
	}
	file, err := s.Create(".", mode)
	if err != nil {
		return nil, err
	}
	if original != nil && flags&os.O_TRUNC == 0 {
		err = s.copyOriginal(file)
	}
	if err != nil {
		file.file.Close()
		return nil, err
	}
	s.preserveFileMetadata = original != nil
	s.skipIfUnchanged = original != nil && flags&os.O_TRUNC == 0
	file.appendMode = flags&os.O_APPEND != 0
	return file, nil
}

func (s *StagedWrite) copyOriginal(file *WriteFile) error {
	source, err := s.entry.Open(os.O_RDONLY, 0)
	if err != nil {
		return err
	}
	defer source.Close()
	// Copy only the original logical length. Finalization verifies its identity
	// and version, so an intervening update cannot be replaced by stale bytes.
	if _, err := io.CopyN(file.file, source, s.baseSize); err != nil {
		return err
	}
	if _, err := file.file.Seek(0, io.SeekStart); err != nil {
		return err
	}
	file.size, s.size = s.baseSize, s.baseSize
	return nil
}
