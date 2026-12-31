// Package cache remembers values that are slow to load.
package cache

import "sync"

// Cache calls load for each key once, and remembers what it returned. Several
// goroutines can use it at the same time.
type Cache struct {
	load func(key string) string

	mu     sync.Mutex
	values map[string]func() string
}

// New returns an empty cache.
func New(load func(key string) string) *Cache {
	return &Cache{load: load, values: map[string]func() string{}}
}

// Get returns the key's value.
func (c *Cache) Get(key string) string {
	c.mu.Lock()
	v, ok := c.values[key]
	if !ok {
		v = sync.OnceValue(func() string { return c.load(key) })
		c.values[key] = v
	}
	c.mu.Unlock()
	return v()
}
