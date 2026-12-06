package auth

import (
	"sync"
	"time"
)

// Limiter is a bounded in-memory fixed-window limiter. It is per-process;
// Redis-backed limiting arrives with multi-instance deployment (Phase 1
// note in AGENTS.md). Keys must not contain raw secrets.
type Limiter struct {
	mu     sync.Mutex
	limit  int
	window time.Duration
	now    func() time.Time
	hits   map[string]*bucket
}

type bucket struct {
	start time.Time
	count int
}

func NewLimiter(limit int, window time.Duration, now func() time.Time) *Limiter {
	if now == nil {
		now = time.Now
	}
	return &Limiter{limit: limit, window: window, now: now, hits: map[string]*bucket{}}
}

// Allow records an attempt; false means rate limited (with retry delay).
func (l *Limiter) Allow(key string) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	b, ok := l.hits[key]
	if !ok || now.Sub(b.start) >= l.window {
		// Opportunistic cleanup keeps the map bounded.
		if len(l.hits) > 10000 {
			for k, v := range l.hits {
				if now.Sub(v.start) >= l.window {
					delete(l.hits, k)
				}
			}
		}
		l.hits[key] = &bucket{start: now, count: 1}
		return true, 0
	}
	if b.count >= l.limit {
		return false, l.window - now.Sub(b.start)
	}
	b.count++
	return true, 0
}
