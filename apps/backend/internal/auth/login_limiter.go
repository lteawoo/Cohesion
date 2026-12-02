package auth

import (
	"sync"
	"time"
)

type loginLimiter struct {
	mu        sync.Mutex
	limit     int
	window    time.Duration
	now       func() time.Time
	buckets   map[string]*loginBucket
	nextSweep time.Time
}

type loginBucket struct {
	expires  time.Time
	failures int
	inFlight int
}

func newLoginLimiter(limit int, window time.Duration, now func() time.Time) *loginLimiter {
	return &loginLimiter{limit: limit, window: window, now: now, buckets: make(map[string]*loginBucket)}
}

func (l *loginLimiter) begin(ip string) (*loginBucket, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.now()
	if !now.Before(l.nextSweep) {
		for key, bucket := range l.buckets {
			if !now.Before(bucket.expires) {
				delete(l.buckets, key)
			}
		}
		l.nextSweep = now.Add(l.window)
	}

	bucket := l.buckets[ip]
	if bucket == nil || !now.Before(bucket.expires) {
		bucket = &loginBucket{expires: now.Add(l.window)}
		l.buckets[ip] = bucket
	}
	// Reserve a slot before bcrypt so parallel requests share the same limit.
	if bucket.failures+bucket.inFlight >= l.limit {
		return nil, bucket.expires.Sub(now)
	}
	bucket.inFlight++
	return bucket, 0
}

func (l *loginLimiter) finish(ip string, bucket *loginBucket, err error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.buckets[ip] != bucket {
		return
	}

	bucket.inFlight--
	switch err {
	case nil:
		bucket.failures = 0
	case ErrInvalidCredentials:
		bucket.failures++
	}
	if bucket.failures == 0 && bucket.inFlight == 0 {
		delete(l.buckets, ip)
	}
}
