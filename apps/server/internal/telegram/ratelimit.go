package telegram

import (
	"sync"
	"time"
)

const maxLimiterUsers = 4096

// userRateLimiter enforces a bounded per-Telegram-user sliding window limit so one noisy
// user cannot starve other users or brute-force /link tokens.
type userRateLimiter struct {
	mu          sync.Mutex
	entries     map[int64][]time.Time
	limit       int
	window      time.Duration
	lastCleanup time.Time
}

func newUserRateLimiter(limit int, window time.Duration) *userRateLimiter {
	return &userRateLimiter{
		entries:     make(map[int64][]time.Time),
		limit:       limit,
		window:      window,
		lastCleanup: time.Now(),
	}
}

func (l *userRateLimiter) Allow(userID int64) bool {
	if l == nil || l.limit <= 0 {
		return true
	}
	now := time.Now()
	cutoff := now.Add(-l.window)

	l.mu.Lock()
	defer l.mu.Unlock()

	if now.Sub(l.lastCleanup) > time.Minute || len(l.entries) >= maxLimiterUsers {
		for k, times := range l.entries {
			kept := pruneExpired(times, cutoff)
			if len(kept) == 0 {
				delete(l.entries, k)
			} else {
				l.entries[k] = kept
			}
		}
		if len(l.entries) >= maxLimiterUsers {
			l.entries = make(map[int64][]time.Time)
		}
		l.lastCleanup = now
	}

	kept := pruneExpired(l.entries[userID], cutoff)
	if len(kept) >= l.limit {
		l.entries[userID] = kept
		return false
	}
	l.entries[userID] = append(kept, now)
	return true
}

func pruneExpired(times []time.Time, cutoff time.Time) []time.Time {
	if len(times) == 0 {
		return nil
	}
	kept := times[:0]
	for _, t := range times {
		if t.After(cutoff) {
			kept = append(kept, t)
		}
	}
	return kept
}
