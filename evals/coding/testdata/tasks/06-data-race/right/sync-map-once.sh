# A sync.Map of sync.Once values.
cat >cache.go <<'EOF'
// Package cache remembers values that are slow to load.
package cache

import "sync"

type slot struct {
	once  sync.Once
	value string
}

// Cache calls load for each key once, and remembers what it returned. Several
// goroutines can use it at the same time.
type Cache struct {
	load  func(key string) string
	slots sync.Map
}

// New returns an empty cache.
func New(load func(key string) string) *Cache {
	return &Cache{load: load}
}

// Get returns the key's value.
func (c *Cache) Get(key string) string {
	v, _ := c.slots.LoadOrStore(key, &slot{})
	s := v.(*slot)
	s.once.Do(func() { s.value = c.load(key) })
	return s.value
}
EOF
