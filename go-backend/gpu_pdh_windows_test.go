//go:build windows

package main

import (
	"testing"
	"time"
)

// A fresh cache must be returned without touching DXGI. The TTL is the only
// refresh trigger, which is what stops counter LUIDs that DXGI never reports
// (for example a virtual display driver) from forcing re-enumeration on every
// sample.
func TestAdaptersFromCacheKeepsFreshEntries(t *testing.T) {
	cache := &gpuAdapterCache{
		fetchedAt: time.Now(),
		adapters:  []gpuAdapterInfo{{LUID: 0xDEAD, Name: "Cached Adapter"}},
	}

	got := adaptersFromCache(cache)

	if len(got) != 1 || got[0].Name != "Cached Adapter" {
		t.Fatalf("adapters = %+v, want the cached entry without re-enumeration", got)
	}
}
