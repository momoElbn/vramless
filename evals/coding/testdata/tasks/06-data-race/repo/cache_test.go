package cache

import (
	"strings"
	"sync"
	"testing"
)

func TestGet(t *testing.T) {
	c := New(strings.ToUpper)
	var wg sync.WaitGroup
	for range 10 {
		wg.Go(func() {
			if got := c.Get("a"); got != "A" {
				t.Errorf("Get = %q, want A", got)
			}
		})
	}
	wg.Wait()
}
