package nodes

import "testing"

// webPThreadBudget derives the concurrent WebP transcoding cap from the
// effective CPU budget, so a CPU-limited container does not admit several times
// more conversions than its quota. The floor of one keeps transcoding available
// on small budgets.
func TestWebPThreadBudget(t *testing.T) {
	cases := []struct {
		cpu  int
		want int32
	}{
		{cpu: 0, want: 1},
		{cpu: 1, want: 1},
		{cpu: 3, want: 1},
		{cpu: 4, want: 1},
		{cpu: 8, want: 2},
		{cpu: 64, want: 16},
	}
	for _, c := range cases {
		if got := webPThreadBudget(c.cpu); got != c.want {
			t.Fatalf("cpu=%d: got %d, want %d", c.cpu, got, c.want)
		}
	}
}
