package compressions

import "testing"

// generateCompressLevel must select the level from the effective CPU budget so
// a CPU-limited container on a many-core host does not pick an aggressive level
// and spend its quota compressing every response. These cases pin the mapping
// without mutating the process-wide GOMAXPROCS.
func TestGenerateCompressLevelByBudget(t *testing.T) {
	const minLevel, maxLevel = 1, 9

	cases := []struct {
		cpu  int
		want int
	}{
		{cpu: 1, want: minLevel},  // 1-CPU quota on a big host stays fast
		{cpu: 2, want: minLevel},
		{cpu: 15, want: minLevel},
		{cpu: 16, want: 3},
		{cpu: 31, want: 3},
		{cpu: 32, want: 5},
		{cpu: 128, want: 5},
	}
	for _, c := range cases {
		if got := generateCompressLevel(minLevel, maxLevel, c.cpu); got != c.want {
			t.Fatalf("cpu=%d: got level %d, want %d", c.cpu, got, c.want)
		}
	}

	// The ceiling never exceeds the caller's maxLevel regardless of CPU budget.
	if got := generateCompressLevel(1, 2, 128); got < 1 || got > 2 {
		t.Fatalf("level %d out of [1,2] range for a low max", got)
	}

	// effectiveCPU reports a positive budget and never exceeds host cores.
	if n := effectiveCPU(); n <= 0 {
		t.Fatalf("effectiveCPU returned non-positive budget %d", n)
	}
}
