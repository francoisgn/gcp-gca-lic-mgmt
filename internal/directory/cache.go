package directory

import (
	"context"
	"strings"
	"sync"
	"time"
)

// Cached keeps the answers of next for ttl, at most maxEntries of them
// (default 10000). Only found accounts are kept: "not found" and failures are
// always asked again. ttl <= 0 returns next unchanged.
//
// The cache lives in the process: each instance and each job run has its own.
func Cached(next Client, ttl time.Duration, maxEntries int) Client {
	if ttl <= 0 {
		return next
	}
	if maxEntries <= 0 {
		maxEntries = 10000
	}
	return &cached{next: next, ttl: ttl, max: maxEntries, now: time.Now, entries: map[string]cacheEntry{}}
}

type cached struct {
	next Client
	ttl  time.Duration
	max  int
	now  func() time.Time

	mu      sync.Mutex
	entries map[string]cacheEntry
}

type cacheEntry struct {
	acc     Account
	expires time.Time
}

func (c *cached) Lookup(ctx context.Context, email string) (Account, error) {
	key := strings.ToLower(strings.TrimSpace(email))
	c.mu.Lock()
	e, ok := c.entries[key]
	if ok && !c.now().Before(e.expires) {
		delete(c.entries, key)
		ok = false
	}
	c.mu.Unlock()
	if ok {
		acc := e.acc
		acc.Email = email
		return acc, nil
	}
	acc, err := c.next.Lookup(ctx, email)
	if err != nil {
		return acc, err
	}
	c.mu.Lock()
	if _, exists := c.entries[key]; !exists && len(c.entries) >= c.max {
		c.evict()
	}
	c.entries[key] = cacheEntry{acc: acc, expires: c.now().Add(c.ttl)}
	c.mu.Unlock()
	return acc, nil
}

// evict makes room for one entry: expired entries go first, then any entry.
func (c *cached) evict() {
	now := c.now()
	for k, e := range c.entries {
		if !now.Before(e.expires) {
			delete(c.entries, k)
		}
	}
	for k := range c.entries {
		if len(c.entries) < c.max {
			return
		}
		delete(c.entries, k)
	}
}
