// Copyright 2026 GoEdge. All rights reserved.

package kvstore

import "testing"

func TestBlockCacheBytes(t *testing.T) {
	const mb = 1 << 20
	for budget, want := range map[uint64]int64{
		0:               16 * mb,
		128 * mb:        12 * mb,
		282 * mb:        282 * mb / 16,
		1 << 30:         64 * mb,
		16 << 30:        256 * mb,
		uint64(1 << 40): 256 * mb,
	} {
		got := blockCacheBytes(budget)
		if got != want {
			t.Errorf("blockCacheBytes(%d)=%d want %d", budget, got, want)
		}
		if minLeave := int64(22 * memTableBytes(budget)); got <= minLeave {
			t.Errorf("budget %d: blockCacheBytes(%d) would be starved by 11 stores * 2 memtables (%d)", budget, got, minLeave)
		}
	}
}

func TestMemTableBytes(t *testing.T) {
	const kb = 1 << 10
	const mb = 1 << 20
	for budget, want := range map[uint64]uint64{
		0:         256 * kb,
		282 * mb:  256 * kb,
		1 << 30:   1 * mb,
		4 << 30:   2 * mb,
		16 << 30:  4 * mb,
		200 << 30: 4 * mb,
	} {
		if got := memTableBytes(budget); got != want {
			t.Errorf("memTableBytes(%d)=%d want %d", budget, got, want)
		}
	}
}
