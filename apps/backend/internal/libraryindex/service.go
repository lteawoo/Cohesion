// Package libraryindex maintains the searchable space catalog and its derived thumbnails.
package libraryindex

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/fsnotify/fsnotify"
	"taeu.kr/cohesion/internal/platform/fsops"
	"taeu.kr/cohesion/internal/space"
	spacestore "taeu.kr/cohesion/internal/space/store"
)

const reconcileInterval = 5 * time.Minute
const searchFreshnessWait = 2 * time.Second

type Renderer func(context.Context, *os.File) ([]byte, error)
type Service struct {
	// scanActivity is guarded by mu and exists only while a walk is in progress.
	metrics      map[int64]*progressMetrics
	lastWork     time.Time
	rootChanged  map[int64]bool
	scanActivity map[int64]ActivityItem

	db       *sql.DB
	search   *spacestore.SearchIndexStore
	render   Renderer
	excludes func(string) (bool, error)
	mu       sync.Mutex
	pending  map[int64]map[string]bool
	progress map[int64]int
	roots    map[int64]string
	watcher  *catalogWatcher
	polling  map[int64]string // Roots over the kqueue limit, owned by the reconciliation loop.
	changed  chan struct{}
	work     chan struct{}

	lockFavoriteWrites func(int64, int64) func()

	// A search captures only generations already requested for its spaces.
	// Space zero denotes a full-library pass.
	generation uint64
	requested  map[int64]uint64
	settled    map[int64]uint64
	advanced   chan struct{}
}

func New(db *sql.DB, render Renderer, exclude ...func(string) (bool, error)) (*Service, error) {
	s := &Service{
		lastWork: time.Now(), db: db, search: spacestore.NewSearchIndexStore(db), render: render,
		rootChanged: make(map[int64]bool), pending: make(map[int64]map[string]bool), progress: make(map[int64]int), roots: make(map[int64]string),
		requested: make(map[int64]uint64), settled: make(map[int64]uint64), advanced: make(chan struct{}),
		changed: make(chan struct{}, 1), work: make(chan struct{}),
	}
	if len(exclude) > 0 {
		s.excludes = exclude[0]
	}
	// A persisted running row belongs to the interrupted process.
	_, err := db.Exec("UPDATE library_thumbnails SET state='queued' WHERE state='running'")
	s.Notify(0)
	return s, err
}
func signal(ch chan struct{}) {
	select {
	case ch <- struct{}{}:
	default:
	}
}

// Notify requests reconciliation of one space. Zero requests all configured spaces.
func (s *Service) Notify(id int64) { s.NotifyPath(id, ".") }
func (s *Service) NotifyPath(id int64, rel string) {
	if rel == "" {
		rel = "."
	}
	if rel != "." && !visiblePath(rel) {
		return
	}
	s.mu.Lock()
	s.generation++
	s.requested[id] = s.generation
	paths := s.pending[id]
	if paths == nil {
		paths = map[string]bool{}
		s.pending[id] = paths
	}
	if !paths["."] {
		if rel == "." || len(paths) >= 2048 {
			s.pending[id] = map[string]bool{".": true}
		} else {
			paths[rel] = true
		}
	}
	s.mu.Unlock()
	signal(s.changed)
}
func (s *Service) MarkSpaceDirty(_ context.Context, id int64) error {
	s.Notify(id)
	return nil
}
func (s *Service) MarkAllDirty(context.Context) error {
	s.Notify(0)
	return nil
}
func visiblePath(rel string) bool {
	native, err := filepath.Localize(rel)
	if err != nil || !filepath.IsLocal(native) {
		return false
	}
	for _, part := range strings.Split(rel, "/") {
		if strings.HasPrefix(part, ".") {
			return false
		}
	}
	return true
}

type ThumbnailKind uint8

const (
	NoThumbnail ThumbnailKind = iota
	PhotoThumbnail
	VideoThumbnail
	PDFThumbnail
	AudioThumbnail
	DocumentThumbnail
)

func ThumbnailKindFor(name string) ThumbnailKind {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".jpg", ".jpeg", ".png", ".gif", ".webp", ".bmp", ".tif", ".tiff":
		return PhotoThumbnail
	case ".mp4", ".mov", ".m4v", ".mkv", ".webm", ".avi", ".mts", ".m2ts", ".mpg", ".mpeg", ".vob", ".wmv", ".asf", ".flv", ".f4v", ".ogv", ".3gp", ".3g2", ".m2v", ".mxf":
		return VideoThumbnail
	case ".pdf":
		return PDFThumbnail
	case ".mp3", ".aac", ".flac", ".m4a", ".m4b", ".ogg", ".oga", ".opus", ".wav":
		return AudioThumbnail
	case ".docx", ".xlsx", ".pptx", ".odt", ".ods", ".odp", ".ora", ".kra", ".epub", ".cbz":
		return DocumentThumbnail
	default:
		return NoThumbnail
	}
}

func CanThumbnail(name string) bool { return ThumbnailKindFor(name) != NoThumbnail }
func IsVideo(name string) bool      { return ThumbnailKindFor(name) == VideoThumbnail }

// Called only by the reconciliation loop, before installing the next set of watches.
func (s *Service) replaceWatcher(ctx context.Context) error {
	native, err := fsnotify.NewWatcher()
	if err != nil {
		return err
	}
	w := &catalogWatcher{Watcher: native, changed: s.onFilesystemChange}
	w.reader.Go(func() { s.watch(ctx, w) })
	s.mu.Lock()
	old := s.watcher
	s.watcher = w
	s.mu.Unlock()
	old.stop()
	return nil
}

func watchLimit(err error) bool {
	return runtime.GOOS == "darwin" && (errors.Is(err, syscall.EMFILE) || errors.Is(err, syscall.ENFILE))
}

// kqueue holds descriptors for individual files, including implicit watches.
// Release them before creating a replacement, which itself needs free descriptors.
func (s *Service) resetLimitedWatcher(ctx context.Context) {
	s.mu.Lock()
	old := s.watcher
	s.watcher = nil
	s.mu.Unlock()
	old.stop()
	if err := s.replaceWatcher(ctx); err != nil {
		slog.Warn("could not restore library watcher", "error", err)
	}
}

func (s *Service) Run(ctx context.Context) {
	var wg sync.WaitGroup
	if err := s.replaceWatcher(ctx); err != nil {
		slog.Warn("library watcher unavailable", "error", err)
	}
	for slot := 0; slot < MaxWorkers; slot++ {
		wg.Add(1)
		go func() { defer wg.Done(); s.worker(ctx, slot) }()
	}
	defer func() {
		s.mu.Lock()
		watcher := s.watcher
		s.watcher = nil
		s.mu.Unlock()
		watcher.stop()
		wg.Wait()
	}()
	s.Notify(0)
	tick := time.NewTicker(reconcileInterval)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			s.Notify(0)
		case <-s.changed:
			// Coalesce the create/write/rename burst from publishing one file.
			select {
			case <-ctx.Done():
				return
			case <-time.After(250 * time.Millisecond):
			}
			if s.watcher != nil && s.watcher.exhausted.Load() {
				s.resetLimitedWatcher(ctx)
			} else if s.watcher == nil || s.watcher.lost.Load() {
				if err := s.replaceWatcher(ctx); err == nil {
					s.Notify(0)
				} else {
					slog.Warn("library watcher unavailable", "error", err)
				}
			}
			if err := s.reconcile(ctx); err != nil && ctx.Err() == nil {
				slog.Warn("library reconciliation", "error", err)
			}
		}
	}
}

func (s *Service) watch(ctx context.Context, w *catalogWatcher) {
	defer w.lost.Store(true)
	for {
		select {
		case <-ctx.Done():
			return
		case err, ok := <-w.Errors:
			if !ok {
				return
			}
			if err != nil {
				if watchLimit(err) {
					w.exhausted.Store(true)
				}
				s.Notify(0)
			}
		case event, ok := <-w.Events:
			if !ok {
				return
			}
			if !event.Has(fsnotify.Create) && !event.Has(fsnotify.Remove) && !event.Has(fsnotify.Rename) && !event.Has(fsnotify.Write) && !event.Has(fsnotify.Chmod) {
				continue
			}
			s.onFilesystemChange(event.Name)
		}
	}
}

type catalogWatcher struct {
	*fsnotify.Watcher
	subtreeWatches
	lost      atomic.Bool
	exhausted atomic.Bool
	faults    sync.Map // root paths with incomplete coverage
	reader    sync.WaitGroup
	changed   func(string)
	// Only the reconciliation loop reads or sets these fields.
	limitErr error
	retire   bool
}

func (w *catalogWatcher) stop() {
	if w == nil {
		return
	}
	w.pruneSubtreeWatches(nil)
	w.Close()
	w.reader.Wait()
}

func (s *Service) onFilesystemChange(name string) {
	s.mu.Lock()
	roots := s.roots // Published maps are replaced, never modified.
	s.mu.Unlock()
	for id, root := range roots {
		if rel, err := filepath.Rel(root, name); err == nil && filepath.IsLocal(rel) {
			s.NotifyPath(id, filepath.ToSlash(rel))
		}
	}
}

func (s *Service) Search(ctx context.Context, ids []int64, query string, limit int) ([]space.SearchIndexResult, error) {
	return s.SearchPage(ctx, ids, space.SearchOptions{Query: query}, limit)
}

func (s *Service) SearchPage(ctx context.Context, ids []int64, options space.SearchOptions, limit int) ([]space.SearchIndexResult, error) {
	if len(ids) == 0 || strings.TrimSpace(options.Query) == "" {
		return []space.SearchIndexResult{}, nil
	}
	if err := s.waitForCatalog(ctx, ids); err != nil {
		return nil, err
	}
	return s.search.SearchEntries(ctx, ids, options, limit)
}

// Wait for writes already reported to the worker. A long walk leaves the last
// committed catalog searchable, and new writes cannot prolong this request.
func (s *Service) waitForCatalog(ctx context.Context, ids []int64) error {
	s.mu.Lock()
	targets := make(map[int64]uint64)
	for _, id := range ids {
		target := max(s.requested[0], s.requested[id])
		if target > max(s.settled[0], s.settled[id]) {
			targets[id] = target
		}
	}
	if len(targets) == 0 {
		s.mu.Unlock()
		return nil
	}
	timer := time.NewTimer(searchFreshnessWait)
	defer timer.Stop()
	for len(targets) > 0 {
		advanced := s.advanced
		s.mu.Unlock()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-timer.C:
			return nil
		case <-advanced:
		}
		s.mu.Lock()
		for id, target := range targets {
			if target <= max(s.settled[0], s.settled[id]) {
				delete(targets, id)
			}
		}
	}
	s.mu.Unlock()
	return nil
}

func (s *Service) finishScan(id int64, generation uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.requested[id] <= generation {
		delete(s.requested, id)
	}
	if id == 0 {
		// The global generation now covers all previous per-space completions,
		// including spaces that have since been removed.
		clear(s.settled)
	}
	s.settled[id] = generation
	close(s.advanced)
	s.advanced = make(chan struct{})
}

// A changed identity at an existing mount path (e.g. an empty mount point)
// must never be reconciled as deletion of the original volume's contents.
func (s *Service) openRoot(ctx context.Context, id int64, rootPath string) (*os.Root, error) {
	if s.excludes != nil {
		block, err := s.excludes(rootPath)
		if err != nil {
			return nil, err
		}
		if block {
			return nil, os.ErrPermission
		}
	}
	root, err := os.OpenRoot(rootPath)
	if err != nil {
		return nil, err
	}
	identity, err := fsops.DirectoryID(root)
	if err == nil {
		var bound string
		err = s.db.QueryRowContext(ctx, "SELECT root_id FROM library_space_state WHERE space_id=?", id).Scan(&bound)
		if errors.Is(err, sql.ErrNoRows) || err == nil && bound == "" {
			_, err = s.db.ExecContext(ctx, `INSERT INTO library_space_state(space_id,root_id) SELECT id,? FROM space WHERE id=?
       ON CONFLICT(space_id) DO UPDATE SET root_id=excluded.root_id WHERE root_id=''`, identity, id)
			if err == nil {
				err = s.db.QueryRowContext(ctx, "SELECT root_id FROM library_space_state WHERE space_id=?", id).Scan(&bound)
			}
		}
		if err == nil && bound != identity {
			err = errRootChanged
		}
	}
	if err != nil {
		root.Close()
		return nil, err
	}
	return root, nil
}
