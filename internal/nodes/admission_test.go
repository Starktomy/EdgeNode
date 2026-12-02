// Copyright 2026 GoEdge. All rights reserved.

package nodes

import (
	"net/http/httptest"
	"sync"
	"testing"
)

func TestAdmitDecision(t *testing.T) {
	const mb = 1 << 20
	cases := []struct {
		name          string
		available     uint64
		known         bool
		floor         uint64
		inflight, max int64
		wantOK        bool
	}{
		{"no floor no cap", 0, false, 0, 1_000_000, 0, true},
		{"floor off ignores low available", 10 * mb, true, 0, 1, 0, true},
		{"unknown available never sheds", 0, false, 48 * mb, 1, 0, true},
		{"known zero available must shed", 0, true, 48 * mb, 1, 0, false},
		{"under floor sheds", 40 * mb, true, 48 * mb, 1, 0, false},
		{"at/above floor ok", 48 * mb, true, 48 * mb, 1, 100, true},
		{"over inflight cap sheds", 100 * mb, true, 0, 101, 100, false},
		{"at inflight cap ok", 100 * mb, true, 0, 100, 100, true},
		{"cap disabled", 100 * mb, true, 0, 1_000_000, 0, true},
	}
	for _, c := range cases {
		ok, retry := admitDecision(c.available, c.known, c.floor, c.inflight, c.max)
		if ok != c.wantOK {
			t.Errorf("%s: ok=%v want %v", c.name, ok, c.wantOK)
		}
		if !ok && retry <= 0 {
			t.Errorf("%s: a rejection must carry a positive Retry-After", c.name)
		}
	}
}

func TestResolveMaxInFlight(t *testing.T) {
	const mb = 1 << 20
	if got := resolveMaxInFlight("off", 512*mb); got != 0 {
		t.Errorf("off should disable the cap, got %d", got)
	}
	if got := resolveMaxInFlight("-1", 512*mb); got != 0 {
		t.Errorf("-1 should disable the cap, got %d", got)
	}
	if got := resolveMaxInFlight("5000", 512*mb); got != 5000 {
		t.Errorf("explicit value should win, got %d", got)
	}
	if got := resolveMaxInFlight("", 512*mb); got != int64(512*mb/inflightBytesPerRequest) {
		t.Errorf("auto 512MB = %d, want %d", got, 512*mb/inflightBytesPerRequest)
	}
	if got := resolveMaxInFlight("", 16*mb); got != minAutoInflight {
		t.Errorf("tiny budget should floor at %d, got %d", minAutoInflight, got)
	}
	if got := resolveMaxInFlight("", 0); got != 0 {
		t.Errorf("unknown budget should give no cap, got %d", got)
	}
}

func TestParseAdmissionSize(t *testing.T) {
	const mb = 1 << 20
	for in, want := range map[string]uint64{"": 0, "garbage": 0, "NaN": 0, "Inf": 0, "1e30GB": 0, "48MB": 48 * mb, "48 MiB": 48 * mb, "1GB": 1 << 30, "262144": 262144} {
		if got := parseAdmissionSize(in); got != want {
			t.Errorf("parseAdmissionSize(%q)=%d want %d", in, got, want)
		}
	}
}

func TestAdmitRequest_ConcurrentRace(t *testing.T) {
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rec := httptest.NewRecorder()
			if admitRequest(rec) {
				releaseRequest()
			}
		}()
	}
	wg.Wait()
}
