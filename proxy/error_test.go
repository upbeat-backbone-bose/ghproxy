package proxy

import (
	"bytes"
	"testing"
	"time"
)

// 回归测试：Add 持有 c.mu 时内部 LRU 逐出若同步回调并再次获取 c.mu，
// 会形成自死锁（Go mutex 不可重入）。以下两个测试必须在超时内完成。

func runWithTimeout(t *testing.T, timeout time.Duration, fn func()) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		defer close(done)
		fn()
	}()
	select {
	case <-done:
	case <-time.After(timeout):
		t.Fatalf("操作超时（%s），疑似死锁", timeout)
	}
}

func TestSizedLRUCache_AddExistingKeyNoDeadlock(t *testing.T) {
	c, err := NewSizedLRUCache(2048)
	if err != nil {
		t.Fatalf("NewSizedLRUCache: %v", err)
	}
	val := bytes.Repeat([]byte{'a'}, 1024)

	runWithTimeout(t, 2*time.Second, func() {
		c.Add("k", val)
		c.Add("k", val)
	})

	if got, ok := c.Get("k"); !ok {
		t.Fatalf("期望键 k 存在")
	} else if len(got) != len(val) {
		t.Fatalf("值长度 = %d, 期望 %d", len(got), len(val))
	}
}

func TestSizedLRUCache_EvictionNoDeadlock(t *testing.T) {
	c, err := NewSizedLRUCache(2048)
	if err != nil {
		t.Fatalf("NewSizedLRUCache: %v", err)
	}
	val := bytes.Repeat([]byte{'b'}, 1024)

	runWithTimeout(t, 2*time.Second, func() {
		for i := range 100 {
			c.Add(string(rune('a'+i%26))+string(rune('0'+i/26)), val)
		}
	})

	if c.currentBytes > c.maxBytes {
		t.Fatalf("currentBytes=%d 超过 maxBytes=%d", c.currentBytes, c.maxBytes)
	}
	if c.cache.Len() > 2 {
		t.Fatalf("缓存条目数 = %d, 期望 <= 2", c.cache.Len())
	}
}
