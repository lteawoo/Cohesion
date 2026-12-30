package handler

import (
	"context"
	"crypto/sha256"
	"io"
	"os"
	"sort"
	"strings"
	"time"

	"taeu.kr/cohesion/internal/libraryindex"
	"taeu.kr/cohesion/internal/protocolfs"
	"taeu.kr/cohesion/internal/space"
)

type storageFile struct {
	libraryindex.StorageFile
	Group  int  `json:"group,omitempty"`
	Keep   bool `json:"keep,omitempty"`
	info   os.FileInfo
	digest [32]byte
}
type storageSpace struct {
	ID      int64                         `json:"id"`
	Usage   *space.SpaceUsage             `json:"usage"`
	History []libraryindex.StorageHistory `json:"history"`
}
type storageReport struct {
	Files       []storageFile  `json:"files"`
	Spaces      []storageSpace `json:"spaces"`
	Unavailable []int64        `json:"unavailable,omitempty"`
	Skipped     int            `json:"skipped"`
	At          time.Time      `json:"at"`
}

func inspectStorageFile(root string, f *storageFile) (os.FileInfo, error) {
	if !validFavoritePath(f.Path) || normalizeRelativePath(f.Path) != f.Path {
		return nil, os.ErrInvalid
	}
	info, err := favoriteInfo(root, f.Path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() != f.Size || !info.ModTime().Equal(f.Modified) || f.info != nil && !os.SameFile(info, f.info) {
		return nil, os.ErrInvalid
	}
	return info, nil
}

func storageDigest(ctx context.Context, root string, f *storageFile, sample bool, buf []byte) ([32]byte, error) {
	var sum [32]byte
	target, err := protocolfs.Resolve(root, f.Path)
	if err != nil {
		return sum, err
	}
	defer target.Dir.Close()
	file, err := target.Open(os.O_RDONLY, 0)
	if err != nil {
		return sum, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !os.SameFile(f.info, info) {
		return sum, os.ErrInvalid
	}
	hash := sha256.New()
	const block = 32 << 10
	if sample && f.Size > block*2 {
		for _, off := range []int64{0, f.Size - block} {
			if _, err = file.ReadAt(buf[:block], off); err != nil {
				return sum, err
			}
			hash.Write(buf[:block])
		}
	} else {
		for {
			if err = ctx.Err(); err != nil {
				return sum, err
			}
			n, e := file.Read(buf)
			hash.Write(buf[:n])
			if e == io.EOF {
				break
			}
			if e != nil {
				return sum, e
			}
		}
	}
	if _, err = inspectStorageFile(root, f); err != nil {
		return sum, err
	}
	copy(sum[:], hash.Sum(nil))
	return sum, nil
}

func (h *Handler) scanStorage(ctx context.Context, j *storageJob) (*storageReport, error) {
	report := &storageReport{Files: []storageFile{}, Spaces: []storageSpace{}}
	for id, root := range j.roots {
		if err := h.libraryIndex.FavoriteRootAvailable(ctx, id, root); err != nil {
			report.Unavailable = append(report.Unavailable, id)
			continue
		}
		files, history, err := h.libraryIndex.StorageFiles(ctx, id, j.user)
		if err != nil {
			return nil, err
		}
		usage, err := h.quotaService.GetSpaceUsage(ctx, id)
		if err != nil {
			report.Unavailable = append(report.Unavailable, id)
			continue
		}
		report.Spaces = append(report.Spaces, storageSpace{id, usage, history})
		j.total.Add(int64(len(files)))
		for _, v := range files {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			f := storageFile{StorageFile: v}
			spaceName := strings.ToLower(usage.SpaceName)
			f.Protected = f.Protected || strings.Contains(spaceName, "backup") || strings.Contains(spaceName, "백업")
			f.info, err = inspectStorageFile(root, &f)
			j.done.Add(1)
			if err != nil {
				report.Skipped++
				continue
			}
			for _, part := range strings.Split(strings.ToLower(f.Path), "/") {
				if strings.Contains(part, "backup") || strings.Contains(part, "백업") {
					f.Protected = true
				}
			}
			if multipleLinks(f.info) {
				f.Keep = true
			}
			report.Files = append(report.Files, f)
		}
	}
	sort.Slice(report.Files, func(i, k int) bool {
		a, b := report.Files[i], report.Files[k]
		if a.Size != b.Size {
			return a.Size > b.Size
		}
		if a.Protected != b.Protected {
			return a.Protected
		}
		if !a.Modified.Equal(b.Modified) {
			return a.Modified.Before(b.Modified)
		}
		if a.SpaceID != b.SpaceID {
			return a.SpaceID < b.SpaceID
		}
		return a.Path < b.Path
	})
	if err := report.findDuplicates(ctx, j); err != nil {
		return nil, err
	}
	report.At = time.Now()
	return report, nil
}

func (r *storageReport) findDuplicates(ctx context.Context, j *storageJob) error {
	buf := make([]byte, 256<<10)
	group := 0
	for start := 0; start < len(r.Files); {
		end := start + 1
		for end < len(r.Files) && r.Files[end].Size == r.Files[start].Size {
			end++
		}
		batch := r.Files[start:end]
		start = end
		if len(batch) < 2 || batch[0].Size == 0 {
			continue
		}
		samples := map[[32]byte][]*storageFile{}
		j.total.Add(int64(len(batch)))
		for i := range batch {
			if batch[i].Keep {
				j.done.Add(1)
				continue
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
			f := &batch[i]
			key, err := storageDigest(ctx, j.roots[f.SpaceID], f, true, buf)
			j.done.Add(1)
			if err != nil {
				r.Skipped++
				f.Keep = true
				continue
			}
			samples[key] = append(samples[key], f)
		}
		for sample, files := range samples {
			if len(files) < 2 {
				continue
			}
			matched := map[[32]byte][]*storageFile{}
			for _, f := range files {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				digest := sample
				if f.Size > 64<<10 {
					j.total.Add(1)
					var err error
					digest, err = storageDigest(ctx, j.roots[f.SpaceID], f, false, buf)
					j.done.Add(1)
					if err != nil {
						r.Skipped++
						f.Keep = true
						continue
					}
				}
				f.digest = digest
				matched[digest] = append(matched[digest], f)
			}
			for _, copies := range matched {
				if len(copies) < 2 {
					continue
				}
				group++
				unique := distinctCopies(copies)
				if len(unique) < 2 {
					continue
				}
				for i, f := range unique {
					f.Group = group
					f.Keep = i == 0
				}
			}
		}
	}
	return ctx.Err()
}
