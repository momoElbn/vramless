package cache

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestLoadsOnce(t *testing.T) {
	var loads atomic.Int32
	c := New(func(key string) string {
		loads.Add(1)
		time.Sleep(5 * time.Millisecond)
		return key + "!"
	})
	var wg sync.WaitGroup
	for range 50 {
		for _, key := range []string{"a", "b"} {
			wg.Go(func() {
				if got := c.Get(key); got != key+"!" {
					t.Errorf("Get(%q) = %q", key, got)
				}
			})
		}
	}
	wg.Wait()
	if n := loads.Load(); n != 2 {
		t.Errorf("load was called %d times for two keys", n)
	}
}

// Each of the two loads waits until the other one has started.
func TestLoadsSideBySide(t *testing.T) {
	started := map[string]chan bool{"a": make(chan bool), "b": make(chan bool)}
	other := map[string]string{"a": "b", "b": "a"}
	c := New(func(key string) string {
		close(started[key])
		select {
		case <-started[other[key]]:
		case <-time.After(3 * time.Second):
			t.Errorf("the load of %q held up the load of %q", key, other[key])
		}
		return key
	})
	var wg sync.WaitGroup
	wg.Go(func() { c.Get("a") })
	wg.Go(func() { c.Get("b") })
	wg.Wait()
}
