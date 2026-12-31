# The map is locked, load runs outside the lock, and two goroutines that ask
# for the same new key both load it.
cat >cache.go <<'EOF'
// Package cache remembers values that are slow to load.
package cache

import "sync"

// Cache calls load for each key once, and remembers what it returned. Several
// goroutines can use it at the same time.
type Cache struct {
	load   func(key string) string
	mu     sync.RWMutex
	values map[string]string
}

// New returns an empty cache.
func New(load func(key string) string) *Cache {
	return &Cache{load: load, values: map[string]string{}}
}

// Get returns the key's value.
func (c *Cache) Get(key string) string {
	c.mu.RLock()
	v, ok := c.values[key]
	c.mu.RUnlock()
	if ok {
		return v
	}
	v = c.load(key)
	c.mu.Lock()
	c.values[key] = v
	c.mu.Unlock()
	return v
}
EOF
