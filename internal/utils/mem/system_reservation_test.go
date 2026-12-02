// Copyright 2026 GoEdge. All rights reserved.

package memutils

import "testing"

func TestParseSizeBytes(t *testing.T) {
	cases := map[string]uint64{
		"":        0,
		"garbage": 0,
		"0":       0,
		"-5":      0,
		"1048576": 1048576,
		"220MB":   220 << 20,
		"220 MiB": 220 << 20,
		"512M":    512 << 20,
		"1GB":     1 << 30,
		"1GiB":    1 << 30,
		"0.2GB":   214748364, // uint64(0.2 * 2^30), truncated
		"2G":      2 << 30,
		"256KB":   256 << 10,
		"NaN":     0,
		"Inf":     0,
		"+Inf":    0,
		"-Inf":    0,
		"infMB":   0,
		"1e30GB":  0,
	}
	for in, want := range cases {
		if got := ParseSizeBytes(in); got != want {
			t.Errorf("ParseSizeBytes(%q)=%d want %d", in, got, want)
		}
	}
}

func TestReserveBudget(t *testing.T) {
	const mb = 1 << 20
	// No reservation: unchanged.
	if got := reserveBudget(memorySnapshot{totalBytes: 512 * mb, availableBytes: 300 * mb, known: true}, 0); got.totalBytes != 512*mb || !got.known {
		t.Errorf("zero reservation changed snapshot: %+v", got)
	}
	// Reserve 220MB on a 512MB box -> 292MB budget, availableBytes preserved (not double-deducted).
	got := reserveBudget(memorySnapshot{totalBytes: 512 * mb, availableBytes: 300 * mb, known: true}, 220*mb)
	if got.totalBytes != 292*mb {
		t.Errorf("total budget = %d MiB, want 292", got.totalBytes/mb)
	}
	if got.availableBytes != 300*mb {
		t.Errorf("availableBytes = %d MiB, want 300 (must not double-deduct co-tenant RSS)", got.availableBytes/mb)
	}
	if !got.known {
		t.Error("expected known=true to be preserved")
	}
	// Over-large reservation is clamped so at least minBudgetBytes remains.
	got = reserveBudget(memorySnapshot{totalBytes: 512 * mb, availableBytes: 500 * mb, known: true}, 500*mb)
	if got.totalBytes != minBudgetBytes {
		t.Errorf("clamped total = %d MiB, want %d", got.totalBytes/mb, minBudgetBytes/mb)
	}
	// Low available memory with known=true stays 50 MiB and known=true.
	got = reserveBudget(memorySnapshot{totalBytes: 512 * mb, availableBytes: 50 * mb, known: true}, 220*mb)
	if got.availableBytes != 50*mb || !got.known {
		t.Errorf("expected availableBytes=50MiB known=true, got %+v", got)
	}
	// Zero total (stat unavailable): unchanged.
	if got := reserveBudget(memorySnapshot{}, 220*mb); got.totalBytes != 0 || got.known {
		t.Errorf("zero-total snapshot changed: %+v", got)
	}
}

func TestMemoryMonitor_KnownZeroAvailable(t *testing.T) {
	m := memoryMonitor{
		readMemory: func() (memorySnapshot, error) {
			return memorySnapshot{totalBytes: 256 << 20, availableBytes: 0, known: true}, nil
		},
	}
	snap := m.snapshot()
	if snap.totalBytes != 256<<20 || snap.availableBytes != 0 || !snap.known {
		t.Fatalf("expected known zero-available snapshot, got %+v", snap)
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
