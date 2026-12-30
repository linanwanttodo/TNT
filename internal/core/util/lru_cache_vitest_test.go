// 预计算 LRU 缓存测试。
// 来源：core/util/LruCache.vitest.ts
package util

import (
	"errors"
	"strconv"
	"testing"
)

func TestPrecalculatedLruCache(t *testing.T) {
	const capacity = 2

	newCache := func(t *testing.T) (*PrecalculatedLruCache[int], *[]string) {
		t.Helper()
		var calls []string
		calculate := func(key string) (*int, error) {
			calls = append(calls, key)
			value, err := strconv.Atoi(key)
			if err != nil {
				return nil, err
			}
			doubled := value * 2
			return &doubled, nil
		}
		return NewPrecalculatedLruCache(calculate, capacity), &calls
	}

	t.Run("should calculate and cache values", func(t *testing.T) {
		cache, calls := newCache(t)
		if err := cache.InitKey("1"); err != nil {
			t.Fatal(err)
		}
		if len(*calls) != 1 || (*calls)[0] != "1" {
			t.Errorf("calculate calls = %v, want [1]", *calls)
		}
		if value, ok := cache.Get("1"); !ok || value != 2 {
			t.Errorf("Get(1) = %v, %v; want 2, true", value, ok)
		}
	})

	t.Run("should not recalculate cached values", func(t *testing.T) {
		cache, calls := newCache(t)
		if err := cache.InitKey("1"); err != nil {
			t.Fatal(err)
		}
		*calls = nil

		if err := cache.InitKey("1"); err != nil {
			t.Fatal(err)
		}
		if len(*calls) != 0 {
			t.Errorf("calculate calls = %v, want none", *calls)
		}
		if value, ok := cache.Get("1"); !ok || value != 2 {
			t.Errorf("Get(1) = %v, %v; want 2, true", value, ok)
		}
	})

	t.Run("should evict least recently used items when capacity is exceeded", func(t *testing.T) {
		cache, _ := newCache(t)
		for _, key := range []string{"1", "2", "3"} {
			if err := cache.InitKey(key); err != nil {
				t.Fatal(err)
			}
		}
		if _, ok := cache.Get("1"); ok {
			t.Error("Get(1) should be evicted")
		}
		if value, ok := cache.Get("2"); !ok || value != 4 {
			t.Errorf("Get(2) = %v, %v; want 4, true", value, ok)
		}
		if value, ok := cache.Get("3"); !ok || value != 6 {
			t.Errorf("Get(3) = %v, %v; want 6, true", value, ok)
		}
	})

	t.Run("should update LRU order when keys are accessed", func(t *testing.T) {
		cache, _ := newCache(t)
		for _, key := range []string{"1", "2", "1", "3"} {
			if err := cache.InitKey(key); err != nil {
				t.Fatal(err)
			}
		}
		if value, ok := cache.Get("1"); !ok || value != 2 {
			t.Errorf("Get(1) = %v, %v; want 2, true", value, ok)
		}
		if _, ok := cache.Get("2"); ok {
			t.Error("Get(2) should be evicted")
		}
		if value, ok := cache.Get("3"); !ok || value != 6 {
			t.Errorf("Get(3) = %v, %v; want 6, true", value, ok)
		}
	})

	t.Run("should handle get for keys not initialized", func(t *testing.T) {
		cache, _ := newCache(t)
		if _, ok := cache.Get("not-initialized"); ok {
			t.Error("Get should not find uninitialized key")
		}
	})

	t.Run("should propagate errors from calculateValue", func(t *testing.T) {
		cache := NewPrecalculatedLruCache(func(key string) (*int, error) {
			return nil, errors.New("Calculation failed")
		}, capacity)
		err := cache.InitKey("error")
		if err == nil || err.Error() != "Calculation failed" {
			t.Errorf("InitKey error = %v, want Calculation failed", err)
		}
		if _, ok := cache.Get("error"); ok {
			t.Error("failed key must not be cached")
		}
	})
}
