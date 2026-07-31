package gitservice

import "sync"

// ClassificationCache memoizes the ahead/behind relationship map produced by a
// single `rev-list --left-right current...upstream` so that paging through a
// repository's history does not recompute the full symmetric difference on
// every page. The relationships for a given (repository, current, upstream)
// triple are immutable — the OIDs are fixed in the history cursor and refer to
// immutable commits — so a cached entry is valid for the lifetime of a
// pagination. Entries are bounded and evicted in insertion order; the cache is
// safe for concurrent use.
//
// A nil *ClassificationCache is valid and disables caching (each page recomputes
// directly), which is the behaviour when a Service is constructed without one.
type ClassificationCache struct {
	mu      sync.Mutex
	entries map[string]map[string]string
	order   []string
	max     int
}

// NewClassificationCache returns a cache holding at most max entries. A max of
// zero or below falls back to a small default.
func NewClassificationCache(max int) *ClassificationCache {
	if max <= 0 {
		max = 64
	}
	return &ClassificationCache{entries: make(map[string]map[string]string, max), max: max}
}

func (c *ClassificationCache) get(key string) (map[string]string, bool) {
	if c == nil {
		return nil, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	relationships, ok := c.entries[key]
	return relationships, ok
}

func (c *ClassificationCache) put(key string, relationships map[string]string) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, exists := c.entries[key]; exists {
		c.entries[key] = relationships
		return
	}
	if len(c.order) >= c.max {
		oldest := c.order[0]
		c.order = c.order[1:]
		delete(c.entries, oldest)
	}
	c.entries[key] = relationships
	c.order = append(c.order, key)
}
