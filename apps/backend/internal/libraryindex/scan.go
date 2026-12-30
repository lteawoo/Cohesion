package libraryindex

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"taeu.kr/cohesion/internal/protocolfs"
)

func (s *Service) reconcile(ctx context.Context) (resultErr error) {
	s.mu.Lock()
	all := s.pending[0] != nil
	pending := s.pending
	generation := s.generation
	s.pending = make(map[int64]map[string]bool)
	s.mu.Unlock()
	if len(pending) == 0 {
		return nil
	}
	defer func() {
		if resultErr == nil {
			return
		}
		if all {
			s.Notify(0)
			return
		}
		for id, paths := range pending {
			for p := range paths {
				s.NotifyPath(id, p)
			}
		}
	}()

	rows, err := s.db.QueryContext(ctx, "SELECT id,space_path FROM space")
	if err != nil {
		return err
	}
	roots := map[int64]string{}
	for rows.Next() {
		var id int64
		var dir string
		if err = rows.Scan(&id, &dir); err != nil {
			break
		}
		roots[id] = filepath.Clean(dir)
	}
	if err == nil {
		err = rows.Err()
	}
	rows.Close()
	if err != nil {
		return err
	}
	s.mu.Lock()
	for id := range s.metrics {
		if roots[id] != s.roots[id] || roots[id] == "" {
			delete(s.metrics, id)
		}
	}
	for id, dir := range s.polling {
		if roots[id] != dir {
			delete(s.polling, id)
		}
	}
	s.roots = roots
	for id := range s.rootChanged {
		if _, ok := roots[id]; !ok {
			delete(s.rootChanged, id)
		}
	}
	w := s.watcher
	s.mu.Unlock()
	if w != nil {
		w.pruneSubtreeWatches(roots)
	}
	delete(pending, 0)
	if all {
		if _, err = s.db.ExecContext(ctx, "DELETE FROM library_scan_history WHERE finished<?", historyCutoff()); err != nil {
			return err
		}
		for id := range roots {
			pending[id] = map[string]bool{".": true}
		}
		if w != nil && w.retire {
			if err := s.replaceWatcher(ctx); err != nil {
				slog.Warn("could not retire library watcher", "error", err)
			}
		} else if w != nil {
			for _, watched := range w.WatchList() {
				keep := false
				for _, dir := range roots {
					rel, err := filepath.Rel(dir, watched)
					if watched == filepath.Dir(dir) || err == nil && filepath.IsLocal(rel) {
						keep = true
						break
					}
				}
				if !keep {
					// kqueue can re-add implicit file watches after Remove during
					// a directory change. This full pass reattaches every live root.
					if runtime.GOOS == "darwin" {
						if err := s.replaceWatcher(ctx); err == nil {
							break
						} else {
							slog.Warn("could not replace library watcher", "error", err)
						}
					}
					_ = w.Remove(watched)
				}
			}
		}
	}
	for id, paths := range pending {
		dir, exists := roots[id]
		if !exists {
			delete(pending, id)
			s.finishScan(id, generation)
			continue
		}
		policy, loadErr := s.policy(ctx, id)
		if loadErr != nil {
			return loadErr
		}
		if policy.Paused {
			delete(pending, id)
			s.finishScan(id, generation)
			continue
		}
		err = s.scanSpace(ctx, id, dir, paths, policy)
		if watchLimit(err) && s.watcher != nil && s.polling[id] != dir && ctx.Err() == nil {
			// A background create may exhaust another root's watches mid-scan.
			// Rebuild first so a synchronous registration identifies the affected root.
			if !s.watcher.exhausted.Load() {
				if s.polling == nil {
					s.polling = make(map[int64]string)
				}
				s.polling[id] = dir
				slog.Warn("watch limit reached, using periodic scans", "space", id)
			}
			s.resetLimitedWatcher(ctx)
			for other := range roots {
				if other != id {
					s.Notify(other)
				}
			}
			err = s.scanSpace(ctx, id, dir, map[string]bool{".": true}, policy)
		}
		s.mu.Lock()
		s.rootChanged[id] = errors.Is(err, errRootChanged)
		s.mu.Unlock()
		if err != nil {
			if ctx.Err() != nil {
				s.Notify(id)
				return ctx.Err()
			}
			if recordErr := s.search.RecordIndexFailure(ctx, id, "Space unavailable"); recordErr != nil {
				s.Notify(id)
				return recordErr
			}
			slog.Warn("could not reconcile space", "space", id, "error", err)
			// A partial or failed walk cannot establish any deletions. Jobs and
			// catalog remain intact, and periodic reconciliation will retry.
			if _, err = s.db.ExecContext(ctx, `INSERT INTO library_space_state(space_id,offline) SELECT id,1 FROM space WHERE id=?
        ON CONFLICT(space_id) DO UPDATE SET offline=1`, id); err != nil {
				s.Notify(id)
				return err
			}
		}
		delete(pending, id)
		s.finishScan(id, generation)
	}
	if all {
		s.finishScan(0, generation)
	}
	return nil
}

type entry struct {
	legacyPoster bool
	dir          bool
	size         int64
	modified     time.Time
	version      string
}

func (s *Service) scanSpace(ctx context.Context, id int64, dir string, paths map[string]bool, policy Policy) (scanErr error) {
	activity := s.startScan(id, paths)
	s.mu.Lock()
	watch := s.watcher
	s.mu.Unlock()
	defer func() {
		if scanErr != nil && ctx.Err() == nil {
			if err := saveScan(ctx, s.db, activity, 0, 1); err != nil {
				slog.Warn("could not record scan failure", "space", id, "error", err)
			}
		}
		s.endScan(id)
	}()
	if watch != nil && s.polling[id] == dir {
		watch.faults.Store(dir, true)
		watch = nil
	}
	if watch != nil {
		if paths["."] {
			watch.faults.Delete(dir)
		}
		if err := watch.Add(filepath.Dir(dir)); err != nil {
			if watchLimit(err) {
				return err
			}
			watch.faults.Store(dir, true)
		}
	}
	root, err := s.openRoot(ctx, id, dir)
	if err != nil {
		return err
	}
	defer root.Close()
	var baseline, offline bool
	if err = s.db.QueryRowContext(ctx, `SELECT offline,EXISTS(SELECT 1 FROM library_recent_baselines WHERE space_id=?)
 FROM library_space_state WHERE space_id=?`, id, id).Scan(&offline, &baseline); err != nil {
		return err
	}
	if !paths["."] && (offline || !baseline) {
		paths = map[string]bool{".": true}
		activity.Scope = ""
		s.mu.Lock()
		s.scanActivity[id] = activity
		s.mu.Unlock()
	}
	old := map[string]entry{}
	fresh := map[string]entry{}
	scopes := make([]string, 0, len(paths))
	for p := range paths {
		scopes = append(scopes, p)
	}
	sort.Strings(scopes)
	completedScopes := map[string]bool{}
	for _, rel := range scopes {
		covered := false
		for parent := path.Dir(rel); ; parent = path.Dir(parent) {
			if completedScopes[parent] {
				covered = true
				break
			}
			if parent == "." {
				break
			}
		}
		if covered {
			continue
		}
		if err = s.readEntries(ctx, id, rel, old); err != nil {
			return err
		}
		if !policy.Enabled || policy.excludes(rel, true) {
			continue
		}
		scope, err := protocolfs.Resolve(dir, rel)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) || errors.Is(err, os.ErrPermission) {
				continue
			}
			return err
		}
		err = s.walk(ctx, scope.Dir, scope.Name, rel, dir, watch, policy, func(p string, info os.FileInfo) {
			e := entry{dir: info.IsDir(), size: info.Size(), modified: info.ModTime()}
			if policy.Thumbnails && info.Mode().IsRegular() && CanThumbnail(p) {
				e.version = fileVersion(info)
			}
			fresh[p] = e
			activity.Discovered = len(fresh)
			s.scanPosition(id, p, activity.Discovered)
		})
		scope.Dir.Close()
		if err != nil {
			return err
		}

		completedScopes[rel] = true
	}
	// Recheck the configured pathname immediately before publishing this walk.
	check, err := s.openRoot(ctx, id, dir)
	if err != nil {
		return err
	}
	check.Close()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// Take a write reservation before any transactional reads.
	if _, err = tx.ExecContext(ctx, "UPDATE library_space_state SET offline=0 WHERE space_id=? AND offline=1", id); err != nil {
		return err
	}
	var version int64
	if err = tx.QueryRowContext(ctx, "SELECT COALESCE((SELECT version FROM library_policy WHERE space_id=?),0)", id).Scan(&version); err != nil {
		return err
	}
	if version != policy.Version {
		// Discard the walk if its rules changed before the write reservation.
		s.Notify(id)
		return nil
	}
	changed := 0
	removedDirectory := false
	now := time.Now()
	summary := scanSummary{Finished: now.UnixMilli(), Scope: activity.Scope, Full: paths["."], Discovered: len(fresh), Changes: []scanChange{}}
	for p, v := range fresh {
		prev, exists := old[p]
		delete(old, p)
		if prev.dir && !v.dir {
			removedDirectory = true
		}
		if exists && v.dir == prev.dir && v.size == prev.size && v.modified.Equal(prev.modified) && v.version == prev.version {
			if prev.legacyPoster && IsVideo(p) {
				_, err = tx.ExecContext(ctx, `UPDATE library_thumbnails SET state='queued',priority=-1,updated=?,next_attempt=0
 WHERE space_id=? AND path=? AND version=? AND state='ready' AND poster_revision=0 AND jpeg IS NOT NULL`, now.UnixMilli(), id, p, v.version)
				if err != nil {
					return err
				}
			}
			continue
		}
		changed++
		if exists {
			summary.change("modified", p)
		} else {
			summary.change("added", p)
		}
		parent := path.Dir(p)
		if parent == "." {
			parent = ""
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO file_search_index(space_id,path,name,folded_name,parent_path,is_dir,size,mod_time)
    VALUES(?,?,?,?,?,?,?,?) ON CONFLICT(space_id,path) DO UPDATE SET
    name=excluded.name,folded_name=excluded.folded_name,parent_path=excluded.parent_path,is_dir=excluded.is_dir,size=excluded.size,mod_time=excluded.mod_time`, id, p, path.Base(p), strings.ToLower(path.Base(p)), parent, v.dir, v.size, v.modified)
		if err != nil {
			return err
		}
		if baseline && !v.dir && (!exists || prev.dir) {
			if _, err = tx.ExecContext(ctx, `INSERT INTO library_recent_added(space_id,path,event_time) VALUES(?,?,?)
 ON CONFLICT(space_id,path) DO NOTHING`, id, p, now.UnixNano()); err != nil {
				return err
			}
		}
		if exists && !prev.dir && v.dir {
			if err = forgetRecentFile(ctx, tx, id, p); err != nil {
				return err
			}
		}
		if v.version != "" {
			err = queue(ctx, tx, id, p, v.version)
		} else if prev.version != "" {
			_, err = tx.ExecContext(ctx, "DELETE FROM library_thumbnails WHERE space_id=? AND path=?", id, p)
		}
		if err != nil {
			return err
		}
	}
	for p, previous := range old {
		changed++
		if policy.excludes(p, previous.dir) {
			summary.change("excluded", p)
		} else {
			summary.change("removed", p)
			if previous.dir {
				removedDirectory = true
			} else {
				if err = forgetRecentFile(ctx, tx, id, p); err != nil {
					return err
				}
			}
		}
		if _, err = tx.ExecContext(ctx, "DELETE FROM file_search_index WHERE space_id=? AND path=?", id, p); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, "DELETE FROM library_thumbnails WHERE space_id=? AND path=?", id, p); err != nil {
			return err
		}
	}
	if !baseline {
		if _, err = tx.ExecContext(ctx, "INSERT OR IGNORE INTO library_recent_baselines(space_id) VALUES(?)", id); err != nil {
			return err
		}
	}
	if changed > 0 {
		if err = summary.save(ctx, tx, id); err != nil {
			return err
		}
		if err = saveScan(ctx, tx, activity, changed, 0); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, "UPDATE library_space_state SET revision=revision+1 WHERE space_id=?", id); err != nil {
			return err
		}
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO file_search_index_state(space_id,dirty,last_indexed_at,updated_at) VALUES(?,0,?,?)
   ON CONFLICT(space_id) DO UPDATE SET dirty=0,last_indexed_at=excluded.last_indexed_at,last_error=NULL,updated_at=excluded.updated_at`, id, now, now); err != nil {
		return err
	}
	// 첫 정상 스캔에서 하루 한 번만 색인 용량을 집계한다.
	if policy.Enabled {
		if _, err = tx.ExecContext(ctx, `INSERT INTO storage_daily(space_id,day,bytes)
 SELECT ?,?,(SELECT COALESCE(SUM(size),0) FROM file_search_index WHERE space_id=? AND is_dir=0)
 WHERE NOT EXISTS(SELECT 1 FROM storage_daily WHERE space_id=? AND day=?)`, id, now.Format(time.DateOnly), id, id, now.Format(time.DateOnly)); err != nil {
			return err
		}
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	// kqueue drops the renamed directory but may keep its descendants open.
	// Retire the watcher once per batch, when all live roots can be reattached.
	if runtime.GOOS == "darwin" && watch != nil && removedDirectory && !watch.retire {
		watch.retire = true
		s.Notify(0)
	}
	s.wakeWorkers()
	return s.reconcileFavorites(ctx, id, dir)
}

func (s *Service) readEntries(ctx context.Context, id int64, rel string, entries map[string]entry) error {
	query := `SELECT f.path,f.is_dir,f.size,f.mod_time,COALESCE(t.version,''),COALESCE(t.state='ready' AND t.poster_revision=0,0) FROM file_search_index f
 LEFT JOIN library_thumbnails t ON t.space_id=f.space_id AND t.path=f.path WHERE f.space_id=?`
	args := []any{id}
	if rel != "." {
		query += " AND (f.path=? OR (f.path>=? AND f.path<?))"
		args = append(args, rel, rel+"/", rel+"0")
	}
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var p string
		var e entry
		if err = rows.Scan(&p, &e.dir, &e.size, &e.modified, &e.version, &e.legacyPoster); err != nil {
			return err
		}
		entries[p] = e
	}
	return rows.Err()
}

// Walk through pinned directories so a rename or symlink substitution cannot
// redirect a subtree scan. ReadDir's bounded batches also cap directory buffers.
func (s *Service) walk(ctx context.Context, parent *os.Root, name, rel, base string, watch *catalogWatcher, policy Policy, visit func(string, os.FileInfo)) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	info, err := parent.Lstat(name)
	if errors.Is(err, os.ErrNotExist) || errors.Is(err, os.ErrPermission) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() && !info.IsDir() {
		return nil
	}
	if policy.excludes(rel, info.IsDir()) {
		return nil
	}
	if rel != "." {
		visit(rel, info)
	}
	if !info.IsDir() {
		return nil
	}
	child, err := parent.OpenRoot(name)
	if errors.Is(err, os.ErrNotExist) || errors.Is(err, os.ErrPermission) {
		return nil
	}
	if err != nil {
		return err
	}
	defer child.Close()
	current, err := child.Stat(".")
	if err != nil {
		return err
	}
	if !os.SameFile(info, current) {
		return nil
	}
	if watch != nil {
		watch.watchDirectory(base, rel)
		if watch.limitErr != nil {
			return watch.limitErr
		}
	}
	fd, err := child.Open(".")
	if errors.Is(err, os.ErrPermission) {
		return nil
	}
	if err != nil {
		return err
	}
	defer fd.Close()
	for {
		names, err := fd.Readdirnames(256)
		for _, n := range names {
			if strings.HasPrefix(n, ".") {
				continue
			}
			if err := s.walk(ctx, child, n, path.Join(rel, n), base, watch, policy, visit); err != nil {
				return err
			}
		}
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
	}
}
