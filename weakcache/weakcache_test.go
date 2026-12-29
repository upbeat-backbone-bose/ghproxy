package weakcache

import (
	"sync"
	"testing"
	"time"
	"weak"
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

func TestNewCacheDefaults(t *testing.T) {
	c := NewCache[string](0, 0)
	defer c.StopCleanup()

	if c.defaultExpiration != DefaultExpiration {
		t.Fatalf("defaultExpiration = %v, 期望 %v", c.defaultExpiration, DefaultExpiration)
	}
}

func TestGetExpired(t *testing.T) {
	c := NewCache[string](5*time.Millisecond, 0)
	defer c.StopCleanup()

	c.Put("k", "v")
	time.Sleep(20 * time.Millisecond)

	got, ok := c.Get("k")
	if ok {
		t.Fatal("过期项不应命中")
	}
	if got != "" {
		t.Fatalf("过期项返回值 = %q, 期望零值", got)
	}
	if c.Size() != 0 {
		t.Fatalf("Size = %d, 期望 0", c.Size())
	}
}

func TestGetMissingAndNilledEntry(t *testing.T) {
	c := NewCache[string](time.Minute, 0)
	defer c.StopCleanup()

	if _, ok := c.Get("nope"); ok {
		t.Fatal("不存在的键不应命中")
	}

	// 模拟已被 GC 回收的弱引用。
	c.data["gone"] = weak.Pointer[cacheEntry[string]]{}
	c.fifoMap["gone"] = c.fifoList.PushFront("gone")

	if _, ok := c.Get("gone"); ok {
		t.Fatal("弱引用已被回收的键不应命中")
	}
	if c.Size() != 0 {
		t.Fatalf("Size = %d, 期望 0", c.Size())
	}
	if _, ok := c.fifoMap["gone"]; ok {
		t.Fatal("fifoMap 中不应残留已回收的键")
	}
}

func TestPutUpdateAndNilledReinsert(t *testing.T) {
	c := NewCache[string](time.Minute, 0)
	defer c.StopCleanup()

	c.Put("k", "v1")
	c.Put("k", "v2")
	if got, ok := c.Get("k"); !ok || got != "v2" {
		t.Fatalf("Get = (%q, %v), 期望 (v2, true)", got, ok)
	}

	// 旧 entry 已被 GC，Put 必须重新插入而不是复用失效条目。
	c.data["k"] = weak.Pointer[cacheEntry[string]]{}
	c.Put("k", "v3")
	if got, ok := c.Get("k"); !ok || got != "v3" {
		t.Fatalf("Get = (%q, %v), 期望 (v3, true)", got, ok)
	}
}

func TestEvictIfNeededFIFO(t *testing.T) {
	c := NewCache[string](time.Minute, 2)
	defer c.StopCleanup()

	c.Put("a", "1")
	c.Put("b", "2")
	c.Put("c", "3")

	if c.Size() != 2 {
		t.Fatalf("Size = %d, 期望 2", c.Size())
	}
	if _, ok := c.Get("a"); ok {
		t.Fatal("最老的条目应被 FIFO 淘汰")
	}
	if got, ok := c.Get("b"); !ok || got != "2" {
		t.Fatalf("Get(b) = (%q, %v), 期望 (2, true)", got, ok)
	}
	if got, ok := c.Get("c"); !ok || got != "3" {
		t.Fatalf("Get(c) = (%q, %v), 期望 (3, true)", got, ok)
	}
}

func TestCleanupExpiredAndGCed(t *testing.T) {
	c := NewCache[string](5*time.Millisecond, 0)
	defer c.StopCleanup()

	c.Put("exp", "v")
	c.data["gc"] = weak.Pointer[cacheEntry[string]]{}
	c.fifoMap["gc"] = c.fifoList.PushFront("gc")

	time.Sleep(20 * time.Millisecond)
	c.cleanupExpiredAndGCed()

	if c.Size() != 0 {
		t.Fatalf("Size = %d, 期望 0", c.Size())
	}
	if len(c.fifoMap) != 0 {
		t.Fatalf("fifoMap 长度 = %d, 期望 0", len(c.fifoMap))
	}
}
