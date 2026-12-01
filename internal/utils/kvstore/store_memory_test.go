// Copyright 2026 GoEdge. All rights reserved.

package kvstore

import "testing"

func TestBlockCacheBytes(t *testing.T) {
	const mb = 1 << 20
	for budget, want := range map[uint64]int64{
		0:               8 * mb, // unknown budget: pebble's per-DB default, once
		128 * mb:        4 * mb, // floor
		282 * mb:        282 * mb / 32,
		1 << 30:         32 * mb,
		16 << 30:        256 * mb, // ceiling
		uint64(1 << 40): 256 * mb,
	} {
		if got := blockCacheBytes(budget); got != want {
			t.Errorf("blockCacheBytes(%d)=%d want %d", budget, got, want)
		}
	}
}

func TestMemTableBytes(t *testing.T) {
	const mb = 1 << 20
	for budget, want := range map[uint64]uint64{
		0:         0,      // unknown: pebble default
		282 * mb:  1 * mb, // sub-GiB
		1 << 30:   0,      // 2 MB would be <= 4: default, as before
		3 << 30:   6 * mb,
		200 << 30: 256 * mb,
	} {
		if got := memTableBytes(budget); got != want {
			t.Errorf("memTableBytes(%d)=%d want %d", budget, got, want)
		}
	}
}
