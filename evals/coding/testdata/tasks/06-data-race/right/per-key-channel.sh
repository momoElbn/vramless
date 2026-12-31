# Each key has an entry that is closed once its value is there: the map is
# locked only to find or add the entry, never while load runs.
cat >cache.go <<'EOF'
// Package cache remembers values that are slow to load.
package cache

import "sync"

type entry struct {
	ready chan struct{}
	value string
}

// Cache calls load for each key once, and remembers what it returned. Several
// goroutines can use it at the same time.
type Cache struct {
	load    func(key string) string
	mu      sync.Mutex
	entries map[string]*entry
}

// New returns an empty cache.
func New(load func(key string) string) *Cache {
	return &Cache{load: load, entries: map[string]*entry{}}
}

// Get returns the key's value.
func (c *Cache) Get(key string) string {
	c.mu.Lock()
	e, ok := c.entries[key]
	if !ok {
		e = &entry{ready: make(chan struct{})}
		c.entries[key] = e
	}
	c.mu.Unlock()
	if ok {
		<-e.ready
		return e.value
	}
	e.value = c.load(key)
	close(e.ready)
	return e.value
}
EOF
