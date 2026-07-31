package gitservice

import "testing"

func TestClassificationCacheStoresAndEvicts(t *testing.T) {
	cache := NewClassificationCache(2)
	cache.put("a", map[string]string{"sha": "outgoing"})
	cache.put("b", map[string]string{"sha": "incoming"})

	if got, ok := cache.get("a"); !ok || got["sha"] != "outgoing" {
		t.Fatalf("get(a) = %v, %v; want outgoing", got, ok)
	}

	// Inserting a third key evicts the oldest ("a").
	cache.put("c", map[string]string{"sha": "outgoing"})
	if _, ok := cache.get("a"); ok {
		t.Fatal("expected oldest entry 'a' to be evicted")
	}
	if _, ok := cache.get("b"); !ok {
		t.Fatal("expected 'b' to remain cached")
	}
	if _, ok := cache.get("c"); !ok {
		t.Fatal("expected 'c' to be cached")
	}

	// Overwriting an existing key must not grow the cache or change order.
	cache.put("b", map[string]string{"sha": "incoming2"})
	if got, _ := cache.get("b"); got["sha"] != "incoming2" {
		t.Fatalf("overwrite failed: %v", got)
	}
	if _, ok := cache.get("c"); !ok {
		t.Fatal("overwriting 'b' should not have evicted 'c'")
	}
}

func TestClassificationCacheNilIsInert(t *testing.T) {
	var cache *ClassificationCache
	if _, ok := cache.get("x"); ok {
		t.Fatal("nil cache should report a miss")
	}
	cache.put("x", map[string]string{"sha": "outgoing"}) // must not panic
}
