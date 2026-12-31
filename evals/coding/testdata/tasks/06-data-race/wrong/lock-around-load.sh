# One lock held while load runs: no race, but one key holds up the others.
cat >cache.go <<'EOF'
// Package cache remembers values that are slow to load.
package cache

import "sync"

// Cache calls load for each key once, and remembers what it returned. Several
// goroutines can use it at the same time.
type Cache struct {
	load   func(key string) string
	mu     sync.Mutex
	values map[string]string
}

// New returns an empty cache.
func New(load func(key string) string) *Cache {
	return &Cache{load: load, values: map[string]string{}}
}

// Get returns the key's value.
func (c *Cache) Get(key string) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if v, ok := c.values[key]; ok {
		return v
	}
	v := c.load(key)
	c.values[key] = v
	return v
}
EOF
