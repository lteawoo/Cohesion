package handler

import (
	"crypto/rand"
	"slices"
	"sync"
	"time"

	"taeu.kr/cohesion/internal/browse"
)

const listingHeader = "X-Cohesion-Listing"

type listingKey struct {
	user, space int64
	root, path  string
}

type listingSnapshot struct {
	key     listingKey
	token   string
	files   []browse.FileInfo
	expires time.Time
}

type listingSnapshots struct {
	mu      sync.Mutex
	entries []listingSnapshot
}

type listingPut struct {
	Index int             `json:"index"`
	File  browse.FileInfo `json:"file"`
}

type listingDelta struct {
	Base   string       `json:"base"`
	Remove []int        `json:"remove"`
	Put    []listingPut `json:"put"`
}

// Only compare immutable listings after a fresh, authorized directory read.
// A miss (including concurrent reuse of a token) gets a full response.
func (c *listingSnapshots) update(key listingKey, base string, files []browse.FileInfo, now time.Time) (string, *listingDelta) {
	const maxFiles = 120000
	if len(files) > maxFiles {
		return "", nil
	}
	next := listingSnapshot{key, rand.Text(), files, now.Add(10 * time.Minute)}
	var previous *listingSnapshot
	c.mu.Lock()
	total := len(files)
	c.entries = slices.DeleteFunc(c.entries, func(s listingSnapshot) bool {
		if !now.Before(s.expires) {
			return true
		}
		if s.key == key && s.token == base {
			previous = &s
			return true
		}
		total += len(s.files)
		return false
	})
	for len(c.entries) >= 8 || total > maxFiles {
		total -= len(c.entries[0].files)
		c.entries = slices.Delete(c.entries, 0, 1)
	}
	c.entries = append(c.entries, next)
	c.mu.Unlock()
	if previous == nil {
		return next.token, nil
	}
	return next.token, diffListing(base, previous.files, files)
}

// Both lists are sorted by directory and name. Removals refer to the old
// positions and insertions to the new ones, regardless of earlier edits.
func diffListing(base string, old, files []browse.FileInfo) *listingDelta {
	d := &listingDelta{base, []int{}, []listingPut{}}
	limit := min(256, len(files))
	for i, j := 0, 0; i < len(old) || j < len(files); {
		switch {
		case i < len(old) && j < len(files) && old[i] == files[j]:
			i++
			j++
		case j == len(files) || i < len(old) && old[i].Before(files[j]):
			d.Remove = append(d.Remove, i)
			i++
		default:
			d.Put = append(d.Put, listingPut{j, files[j]})
			j++
		}
		if len(d.Remove)+len(d.Put) > limit {
			return nil
		}
	}
	return d
}
