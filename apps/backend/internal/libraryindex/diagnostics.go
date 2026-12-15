package libraryindex

import (
	"database/sql"
	"math"
	"time"
)

const stallAfter = 2 * time.Minute

type progressMetrics struct {
	scan, thumbnail time.Time
	samples         []time.Time
}

// Caller holds Service.mu. Samples are bounded even during bulk imports.
func (s *Service) metricsFor(id int64) *progressMetrics {
	if s.metrics == nil {
		s.metrics = make(map[int64]*progressMetrics)
	}
	if s.metrics[id] == nil {
		s.metrics[id] = &progressMetrics{}
	}
	return s.metrics[id]
}

func (s *Service) trackResult(id int64, result sql.Result, terminal bool) {
	if n, err := result.RowsAffected(); err != nil || n == 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	m := s.metricsFor(id)
	m.thumbnail = now
	s.lastWork = now
	if terminal {
		if len(m.samples) == 128 {
			m.samples = m.samples[1:]
		}
		m.samples = append(m.samples, now)
	}
}

func (m *progressMetrics) rate(now time.Time) float64 {
	samples := m.samples
	for len(samples) > 0 && now.Sub(samples[0]) > time.Minute {
		samples = samples[1:]
	}
	if len(samples) < 3 || now.Sub(samples[len(samples)-1]) > 15*time.Second || samples[len(samples)-1].Sub(samples[0]) < time.Second {
		return 0
	}
	return float64(len(samples)-1) / now.Sub(samples[0]).Seconds()
}

type Diagnostics struct {
	Watch            string  `json:"watch"`
	ScanScope        string  `json:"scanScope"`
	Discovered       int     `json:"discovered"`
	LastIndexed      int64   `json:"lastIndexed,omitempty"`
	LastProgress     int64   `json:"lastProgress,omitempty"`
	NextRetry        int64   `json:"nextRetry,omitempty"`
	PerSecond        float64 `json:"perSecond,omitempty"`
	ETA              int     `json:"eta,omitempty"`
	ScanStalled      bool    `json:"scanStalled"`
	ThumbnailStalled bool    `json:"thumbnailStalled"`
}

// Match the outstanding-work partial index. A future retry is not runnable.
const workTiming = `COALESCE(MIN(MAX(t.updated,t.next_attempt)) FILTER(WHERE t.state='queued'),0),
 COALESCE(MAX(t.updated) FILTER(WHERE t.state='running'),0),
 COALESCE(MIN(t.next_attempt) FILTER(WHERE t.state='queued' AND t.next_attempt>unixepoch('subsec')*1000),0)`

type timing struct{ queued, running, retry int64 }

// Called with Service.mu held for both the admin and scoped activity snapshots.
func (s *Service) diagnose(id int64, disabled bool, times timing, now time.Time) Diagnostics {
	scan := s.scanActivity[id]
	d := Diagnostics{ScanScope: scan.Scope, Discovered: scan.Discovered, Watch: "stopped"}
	m := s.metricsFor(id)
	if !m.thumbnail.IsZero() {
		d.LastProgress = m.thumbnail.UnixMilli()
	}
	if disabled {
		return d
	}
	if w := s.watcher; w != nil && !w.lost.Load() {
		d.Watch = "healthy"
		if _, bad := w.faults.Load(s.roots[id]); bad || s.roots[id] == "" {
			d.Watch = "degraded"
		}
	}
	d.NextRetry = times.retry
	d.ScanStalled = scan.ID != "" && now.Sub(m.scan) >= stallAfter
	cutoff := now.Add(-stallAfter).UnixMilli()
	if times.running > 0 {
		d.ThumbnailStalled = max(times.running, d.LastProgress) <= cutoff
	} else if times.queued > 0 {
		// Other spaces can legitimately occupy all worker slots.
		d.ThumbnailStalled = max(times.queued, s.lastWork.UnixMilli()) <= cutoff
	}
	if times.running > 0 && times.retry == 0 {
		d.PerSecond = m.rate(now)
	}
	return d
}

func (d Diagnostics) estimate(remaining int) int {
	if remaining <= 0 || d.PerSecond <= 0 {
		return 0
	}
	return int(math.Ceil(float64(remaining) / d.PerSecond))
}
