package router

import (
	"context"
	"encoding/base64"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestEnsureWireGuardKeyReusesAndRestrictsMode(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "keys", "backbone.key")
	pub1, err := EnsureWireGuardKey(path)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := base64.StdEncoding.DecodeString(pub1)
	if err != nil || len(raw) != 32 {
		t.Fatalf("bad public key %q: %v", pub1, err)
	}
	st, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if st.Mode().Perm() != 0o600 {
		t.Fatalf("key mode = %o, want 0600", st.Mode().Perm())
	}
	pub2, err := EnsureWireGuardKey(path)
	if err != nil || pub2 != pub1 {
		t.Fatalf("second call did not reuse key: pub2=%q err=%v", pub2, err)
	}
}

func TestParseProtocolsHandlesFilteredAndBird2States(t *testing.T) {
	out := `BIRD 2.0.12 ready.
transit_v6 BGP        ---        up     2026-11-07 10:00:02  Established
  BGP state:          Established
    Neighbor address: 2001:db8:ff::1
    Neighbor AS:      65010
    Routes:         250000 imported, 12 filtered, 3 exported, 249988 preferred
ibgp_peer BGP         ---        stop   2026-11-07 10:00:03  Passive
  BGP state:          Passive
`
	entries := ParseProtocols(out)
	if len(entries) != 2 {
		t.Fatalf("entries = %d", len(entries))
	}
	if entries[0].Imported == nil || *entries[0].Imported != 250000 || entries[0].Exported == nil || *entries[0].Exported != 3 {
		t.Fatalf("routes mismatch: imp=%v exp=%v", entries[0].Imported, entries[0].Exported)
	}
	if entries[1].State != "stop" || entries[1].Established {
		t.Fatalf("stop protocol mismatch: %+v", entries[1])
	}
}

func TestCollectorExcludesTunnelsAndHonorsNoFakeDemo(t *testing.T) {
	c := NewCollector(false, nil)
	c.at = time.Now().Add(-2 * time.Second)
	c.ifaces = map[string][2]uint64{
		"eth0":        {1000, 2000},
		"bb_lasvegas": {1000, 2000},
	}

	netPath := filepath.Join(t.TempDir(), "dev")
	if err := os.WriteFile(netPath, []byte("eth0: 2000 0 0 0 0 0 0 0 3000\nbb_lasvegas: 2000 0 0 0 0 0 0 0 3000\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got := readNetDev(netPath)
	if len(got) != 2 || !isVirtualOrTunnelIface("bb_lasvegas") || isVirtualOrTunnelIface("eth0") {
		t.Fatalf("netdev classification unexpected: %v", got)
	}

	// Ensure demo=false without birdc reports BirdOK=false when birdc is absent in PATH.
	t.Setenv("PATH", t.TempDir())
	obs := c.Collect(context.Background())
	if obs.BirdOK || obs.Demo {
		t.Fatalf("without birdc and demo=false, BirdOK/Demo must be false: %+v", obs)
	}
}
