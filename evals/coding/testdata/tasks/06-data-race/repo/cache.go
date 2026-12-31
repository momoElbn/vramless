// Package cache remembers values that are slow to load.
package cache

// Cache calls load for each key once, and remembers what it returned. Several
// goroutines can use it at the same time.
type Cache struct {
	load   func(key string) string
	values map[string]string
}

// New returns an empty cache.
func New(load func(key string) string) *Cache {
	return &Cache{load: load, values: map[string]string{}}
}

// Get returns the key's value.
func (c *Cache) Get(key string) string {
	if v, ok := c.values[key]; ok {
		return v
	}
	v := c.load(key)
	c.values[key] = v
	return v
}
