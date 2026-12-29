package weakcache

import (
	"sync"
	"testing"
	"time"
)

func TestConcurrentPutGet(t *testing.T) {
	c := NewCache[string](time.Minute, 100)
	defer c.StopCleanup()

	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range 500 {
				key := "k1"
				if i%3 == 0 {
					key = "k2"
				}
				c.Put(key, "value")
				_, _ = c.Get(key)
				_ = c.Size()
			}
		}()
	}
	wg.Wait()
}
