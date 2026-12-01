// Copyright 2026 GoEdge. All rights reserved.

package memutils

import "testing"

func TestParseSizeBytes(t *testing.T) {
	cases := map[string]uint64{
		"":            0,
		"garbage":     0,
		"0":           0,
		"-5":          0,
		"1048576":     1048576,
		"220MB":       220 << 20,
		"220 MiB":     220 << 20,
		"512M":        512 << 20,
		"1GB":         1 << 30,
		"1GiB":        1 << 30,
		"0.2GB":       214748364, // uint64(0.2 * 2^30), truncated
		"2G":          2 << 30,
		"256KB":       256 << 10,
	}
	for in, want := range cases {
		if got := parseSizeBytes(in); got != want {
			t.Errorf("parseSizeBytes(%q)=%d want %d", in, got, want)
		}
	}
}

func TestReserveBudget(t *testing.T) {
	const mb = 1 << 20
	// No reservation: unchanged.
	if got := reserveBudget(memorySnapshot{totalBytes: 512 * mb, availableBytes: 300 * mb}, 0); got.totalBytes != 512*mb {
		t.Errorf("zero reservation changed total: %+v", got)
	}
	// Reserve 220MB on a 512MB box -> 292MB budget, available reduced.
	got := reserveBudget(memorySnapshot{totalBytes: 512 * mb, availableBytes: 300 * mb}, 220*mb)
	if got.totalBytes != 292*mb {
		t.Errorf("total budget = %d MiB, want 292", got.totalBytes/mb)
	}
	if got.availableBytes != 80*mb {
		t.Errorf("available budget = %d MiB, want 80", got.availableBytes/mb)
	}
	// Over-large reservation is clamped so at least minBudgetBytes remains.
	got = reserveBudget(memorySnapshot{totalBytes: 512 * mb, availableBytes: 500 * mb}, 500*mb)
	if got.totalBytes != minBudgetBytes {
		t.Errorf("clamped total = %d MiB, want %d", got.totalBytes/mb, minBudgetBytes/mb)
	}
	// available below the reservation floors to 0, never underflows.
	got = reserveBudget(memorySnapshot{totalBytes: 512 * mb, availableBytes: 50 * mb}, 220*mb)
	if got.availableBytes != 0 {
		t.Errorf("available should floor to 0, got %d", got.availableBytes)
	}
	// Zero total (stat unavailable): unchanged.
	if got := reserveBudget(memorySnapshot{}, 220*mb); got.totalBytes != 0 {
		t.Errorf("zero-total snapshot changed: %+v", got)
	}
}

func TestScaleDownSubGiB(t *testing.T) {
	const mb = 1 << 20
	// At or above 1 GiB: unchanged (no regression on normal nodes).
	if got := scaleDownSubGiB(1_000_000, 1<<30); got != 1_000_000 {
		t.Errorf("1 GiB should be unchanged, got %d", got)
	}
	if got := scaleDownSubGiB(500_000, 2<<30); got != 500_000 {
		t.Errorf("2 GiB should be unchanged, got %d", got)
	}
	// 512 MiB budget halves a 1-GiB-floored quantity.
	if got := scaleDownSubGiB(1_000_000, 512*mb); got != 500_000 {
		t.Errorf("512 MiB should halve to 500000, got %d", got)
	}
	// A reserved ~282 MiB budget shrinks further.
	if got := scaleDownSubGiB(1_000_000, 282*mb); got != int(uint64(1_000_000)*uint64(282*mb)/(1<<30)) {
		t.Errorf("282 MiB scaling wrong, got %d", got)
	}
	// Never zero, never negative input surprises.
	if got := scaleDownSubGiB(1, 1*mb); got != 1 {
		t.Errorf("result must floor to 1, got %d", got)
	}
	if got := scaleDownSubGiB(0, 512*mb); got != 0 {
		t.Errorf("zero input stays zero, got %d", got)
	}
	// Unknown budget: unchanged (conservative).
	if got := scaleDownSubGiB(1_000_000, 0); got != 1_000_000 {
		t.Errorf("unknown budget should be unchanged, got %d", got)
	}
}

func TestMemoryGBFloor(t *testing.T) {
	if memoryGB(512<<20) != 1 {
		t.Error("sub-GiB total must floor to 1 GiB for legacy callers")
	}
	if memoryGB(2<<30) != 2 {
		t.Error("2 GiB total must report 2")
	}
}
