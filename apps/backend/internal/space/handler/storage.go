package handler

import (
	"context"
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"os"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"taeu.kr/cohesion/internal/account"
	"taeu.kr/cohesion/internal/audit"
	"taeu.kr/cohesion/internal/auth"
	"taeu.kr/cohesion/internal/platform/web"
)

type storageJobs struct {
	sync.Mutex
	active bool
	byUser map[int64]*storageJob
}
type storageJob struct {
	id          string
	user        int64
	roots       map[int64]string
	cancel      context.CancelFunc
	state       string
	done, total atomic.Int64
	report      *storageReport
	cleaning    bool
	revision    int
}

func (j *storageJob) selectionID() string { return j.id + "." + strconv.Itoa(j.revision) }

func (h *Handler) storageRoots(r *http.Request, c *auth.Claims) (map[int64]string, *web.Error) {
	spaces, e := h.readableLibrarySpaces(r.Context(), c.Username)
	if e != nil {
		return nil, e
	}
	roots := map[int64]string{}
	for _, sp := range spaces {
		roots[sp.ID] = sp.SpacePath
	}
	return roots, nil
}

func (h *Handler) handleStorage(w http.ResponseWriter, r *http.Request) *web.Error {
	w.Header().Set("Cache-Control", "private, no-store")
	c, ok := auth.ClaimsFromContext(r.Context())
	if !ok || c.UserID <= 0 {
		return &web.Error{Code: 401, Message: "Unauthorized"}
	}
	if h.libraryIndex == nil {
		return &web.Error{Code: 503, Message: "Index unavailable"}
	}
	roots, e := h.storageRoots(r, c)
	if e != nil {
		return e
	}
	jobs := &h.storage
	jobs.Lock()
	j := jobs.byUser[c.UserID]
	if j != nil && !maps.Equal(j.roots, roots) {
		j.cancel()
		delete(jobs.byUser, c.UserID)
		j = nil
	}
	switch r.Method {
	case http.MethodPost:
		if jobs.active || j != nil && j.cleaning {
			jobs.Unlock()
			return &web.Error{Code: 409, Message: "Storage analysis busy"}
		}
		if jobs.byUser == nil {
			jobs.byUser = make(map[int64]*storageJob)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Hour)
		token, err := generateDownloadTicketToken()
		if err != nil {
			cancel()
			jobs.Unlock()
			return uploadIOError(err)
		}
		j = &storageJob{id: token, user: c.UserID, roots: roots, cancel: cancel, state: "running"}
		jobs.active = true
		jobs.byUser[c.UserID] = j
		go h.runStorage(ctx, c.UserID, j)
	case http.MethodDelete:
		if query := r.URL.Query(); query.Has("id") && (j == nil || query.Get("id") != j.selectionID()) {
			jobs.Unlock()
			return &web.Error{Code: 409, Message: "Refresh analysis"}
		}
		if j != nil && j.state == "running" {
			j.cancel()
		}
	case http.MethodGet:
	default:
		jobs.Unlock()
		return &web.Error{Code: 405, Message: "Method not allowed"}
	}
	result := map[string]any{"state": "idle"}
	if j != nil {
		result = map[string]any{"id": j.selectionID(), "state": j.state, "done": j.done.Load(), "total": j.total.Load()}
		if r.URL.Query().Get("summary") != "1" {
			result["report"] = j.report
		}
	}
	jobs.Unlock()
	w.Header().Set("Content-Type", "application/json")
	return writeStorage(w, result)
}

func writeStorage(w http.ResponseWriter, value any) *web.Error {
	if err := json.NewEncoder(w).Encode(value); err != nil {
		return &web.Error{Code: 500, Message: "Storage response failed", Err: err}
	}
	return nil
}

func (h *Handler) runStorage(ctx context.Context, user int64, j *storageJob) {
	defer j.cancel()
	report, err := h.scanStorage(ctx, j)
	jobs := &h.storage
	jobs.Lock()
	defer jobs.Unlock()
	jobs.active = false
	switch {
	case ctx.Err() != nil:
		j.state = "cancelled"
	case err != nil:
		j.state = "failed"
	default:
		j.state = "ready"
		j.report = report
	}
	// Capture only the ID so replacing a report immediately releases its file list.
	id := j.id
	time.AfterFunc(30*time.Minute, func() {
		jobs.Lock()
		defer jobs.Unlock()
		if current := jobs.byUser[user]; current != nil && current.id == id {
			delete(jobs.byUser, user)
		}
	})
}

// Keep null distinct from index zero when decoding a destructive request.
type storageSelection struct {
	ID      string `json:"id"`
	Items   []*int `json:"items"`
	Keepers []*int `json:"keepers"`
}

func (s storageSelection) overrides(report *storageReport) (map[int]int, bool) {
	selected := map[int]bool{}
	groups := map[int]bool{}
	for _, i := range s.Items {
		if i == nil || *i < 0 || *i >= len(report.Files) || selected[*i] {
			return nil, false
		}
		selected[*i] = true
		groups[report.Files[*i].Group] = true
	}
	overrides := map[int]int{}
	for _, i := range s.Keepers {
		if i == nil || *i < 0 || *i >= len(report.Files) || selected[*i] {
			return nil, false
		}
		group := report.Files[*i].Group
		if _, exists := overrides[group]; exists || group == 0 || !groups[group] {
			return nil, false
		}
		overrides[group] = *i
	}
	return overrides, true
}

func (h *Handler) handleStorageTrash(w http.ResponseWriter, r *http.Request) *web.Error {
	w.Header().Set("Cache-Control", "private, no-store")
	if r.Method != http.MethodPost {
		return &web.Error{Code: 405, Message: "Method not allowed"}
	}
	c, ok := auth.ClaimsFromContext(r.Context())
	if !ok || c.UserID <= 0 {
		return &web.Error{Code: 401, Message: "Unauthorized"}
	}
	var req storageSelection
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384))
	if decoder.Decode(&req) != nil || decoder.Decode(new(any)) != io.EOF || len(req.Items) == 0 || len(req.Items) > 100 || len(req.Keepers) > len(req.Items) {
		return &web.Error{Code: 400, Message: "Invalid selection"}
	}
	roots, e := h.storageRoots(r, c)
	if e != nil {
		return e
	}
	h.storage.Lock()
	j := h.storage.byUser[c.UserID]
	if j == nil || j.selectionID() != req.ID || j.state != "ready" || j.cleaning || !maps.Equal(j.roots, roots) {
		h.storage.Unlock()
		return &web.Error{Code: 409, Message: "Refresh analysis"}
	}
	overrides, valid := req.overrides(j.report)
	if !valid {
		h.storage.Unlock()
		return &web.Error{Code: 400, Message: "Invalid selection"}
	}
	j.cleaning = true
	h.storage.Unlock()
	keep := map[int]*storageFile{}
	for i := range j.report.Files {
		f := &j.report.Files[i]
		if f.Keep && f.Group != 0 {
			keep[f.Group] = f
		}
	}
	for group, index := range overrides {
		keep[group] = &j.report.Files[index]
	}
	moved, skipped := []int{}, []int{}
	for _, index := range req.Items {
		i := *index
		// GET readers still hold this snapshot. Change only the local copy.
		f := j.report.Files[i]
		if _, ok := overrides[f.Group]; ok {
			f.Keep = false
		}
		if h.moveStorageFile(r, j, &f, keep[f.Group]) {
			moved = append(moved, i)
		} else {
			skipped = append(skipped, i)
		}
	}
	var next *storageReport
	if len(moved) > 0 {
		next = j.report.afterMove(moved, overrides)
	}
	h.storage.Lock()
	j.cleaning = false
	if len(moved) > 0 {
		// Never reuse an index from a previous selection with the new file list.
		j.report = next
		j.revision++
	}
	h.storage.Unlock()
	w.Header().Set("Content-Type", "application/json")
	return writeStorage(w, map[string]any{"moved": moved, "skipped": skipped})
}

func (r *storageReport) afterMove(moved []int, overrides map[int]int) *storageReport {
	next := *r
	next.Files = make([]storageFile, 0, len(r.Files))
	next.Spaces = append([]storageSpace(nil), r.Spaces...)
	removed := map[int]bool{}
	sizes := map[int64]int64{}
	changed := map[int]bool{}
	for _, index := range moved {
		removed[index] = true
		f := r.Files[index]
		changed[f.Group] = true
		sizes[f.SpaceID] += f.Size
	}
	counts := map[int]int{}
	for i, f := range r.Files {
		if !removed[i] {
			if keeper, ok := overrides[f.Group]; ok && changed[f.Group] {
				f.Keep = i == keeper
			}
			next.Files = append(next.Files, f)
			counts[f.Group]++
		}
	}
	for i, f := range next.Files {
		if f.Group != 0 && counts[f.Group] == 1 {
			next.Files[i].Group = 0
		}
	}
	for i, sp := range next.Spaces {
		usage := *sp.Usage
		usage.TrashBytes += sizes[sp.ID]
		usage.FileBytes = max(0, usage.FileBytes-sizes[sp.ID])
		next.Spaces[i].Usage = &usage
	}
	return &next
}

func (h *Handler) moveStorageFile(r *http.Request, j *storageJob, f, keeper *storageFile) bool {
	if f.Keep || f.Group != 0 && keeper == nil || keeper != nil && (keeper.Group != f.Group || f.Group == 0 || os.SameFile(f.info, keeper.info)) {
		return false
	}
	other := f.SpaceID
	if keeper != nil {
		other = keeper.SpaceID
	}
	if h.ensureSpacePermission(r, f.SpaceID, account.PermissionWrite) != nil {
		return false
	}
	sp, e := h.getSpace(r, f.SpaceID)
	if e != nil || sp.SpacePath != j.roots[f.SpaceID] {
		return false
	}
	if keeper != nil {
		if h.ensureSpacePermission(r, other, account.PermissionRead) != nil {
			return false
		}
		k, e := h.getSpace(r, other)
		if e != nil || k.SpacePath != j.roots[other] || !h.libraryIndex.StorageCurrent(r.Context(), keeper.StorageFile) {
			return false
		}
		buf := make([]byte, 256<<10)
		for _, v := range []*storageFile{keeper, f} {
			sum, err := storageDigest(r.Context(), j.roots[v.SpaceID], v, false, buf)
			if err != nil || sum != f.digest {
				return false
			}
		}
	}
	unlock := h.lockTransferSpaces(f.SpaceID, other)
	defer unlock()
	if keeper != nil {
		k, e := h.getSpace(r, other)
		if e != nil || k.SpacePath != j.roots[other] || h.ensureSpacePermission(r, other, account.PermissionRead) != nil ||
			h.libraryIndex.FavoriteRootAvailable(r.Context(), other, k.SpacePath) != nil ||
			!h.libraryIndex.StorageCurrent(r.Context(), keeper.StorageFile) {
			return false
		}
		if _, err := inspectStorageFile(k.SpacePath, keeper); err != nil {
			return false
		}
	}
	// Reading two large copies can outlive a permission or mount change.
	sp, e = h.getSpace(r, f.SpaceID)
	if e != nil || sp.SpacePath != j.roots[f.SpaceID] || h.ensureSpacePermission(r, f.SpaceID, account.PermissionWrite) != nil ||
		h.libraryIndex.FavoriteRootAvailable(r.Context(), f.SpaceID, sp.SpacePath) != nil ||
		!h.libraryIndex.StorageCurrent(r.Context(), f.StorageFile) {
		return false
	}
	if info, err := inspectStorageFile(sp.SpacePath, f); err != nil || multipleLinks(info) {
		return false
	}
	// Role permissions may have changed while hashing a large pair.
	if h.canReceiveFiles != nil {
		claims, ok := auth.ClaimsFromContext(r.Context())
		if !ok {
			return false
		}
		allowed, err := h.canReceiveFiles(r.Context(), claims.UserID, f.SpaceID)
		if !allowed || err != nil {
			return false
		}
	}
	_, err := h.softDeleteLocked(r, sp, f.Path, f.info)
	result := audit.ResultSuccess
	if err != nil {
		result = audit.ResultFailure
	}
	h.recordSpaceAudit(r, audit.Event{Action: "file.delete", Result: result, Target: f.Path, Metadata: map[string]any{"analysis": "storage"}}, f.SpaceID)
	return err == nil
}
