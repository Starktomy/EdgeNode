package configs_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/TeaOSLab/EdgeNode/internal/configs"
	"go.yaml.in/yaml/v3"
)

func TestAPIConfig_RoleAndWriteFile(t *testing.T) {
	cfg := &configs.APIConfig{
		RPCEndpoints: []string{"https://api.example.com:8001"},
		NodeId:       "node-1",
		Secret:       "secret-1",
	}
	if err := cfg.Init(); err != nil {
		t.Fatalf("empty role init failed: %v", err)
	}
	if cfg.Role != "" {
		t.Fatalf("expected empty role preserved before runtime default, got %q", cfg.Role)
	}

	cfg.Role = "  ROUTER  "
	if err := cfg.Init(); err != nil {
		t.Fatalf("router role init failed: %v", err)
	}
	if cfg.Role != "router" {
		t.Fatalf("expected normalized role 'router', got %q", cfg.Role)
	}

	cfg.Role = "Both"
	cfg.Router = &configs.RouterConfig{
		InventoryNode: "hkg-01",
		Interval:      "15s",
		WGKeyFile:     "backbone.key",
		MgmtWGKeyFile: "management.key",
		Demo:          true,
	}
	if err := cfg.Init(); err != nil {
		t.Fatalf("both role init failed: %v", err)
	}
	if cfg.Role != "both" {
		t.Fatalf("expected normalized role 'both', got %q", cfg.Role)
	}

	bad := *cfg
	bad.Role = "edge-router-invalid"
	if err := bad.Init(); err == nil {
		t.Fatal("expected error for invalid role")
	}

	target := filepath.Join(t.TempDir(), "api_node.yaml")
	if err := cfg.WriteFile(target); err != nil {
		t.Fatalf("WriteFile failed: %v", err)
	}

	info, err := os.Stat(target)
	if err != nil {
		t.Fatalf("stat failed: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("expected 0600 permissions on api_node.yaml, got %04o", perm)
	}

	raw, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("read failed: %v", err)
	}
	var roundTrip configs.APIConfig
	if err := yaml.Unmarshal(raw, &roundTrip); err != nil {
		t.Fatalf("unmarshal failed: %v", err)
	}
	if err := roundTrip.Init(); err != nil {
		t.Fatalf("roundTrip init failed: %v", err)
	}
	if roundTrip.Role != "both" || roundTrip.Router == nil || roundTrip.Router.InventoryNode != "hkg-01" || roundTrip.Router.Interval != "15s" || !roundTrip.Router.Demo {
		t.Fatalf("unexpected round-trip config: %+v / router=%+v", roundTrip, roundTrip.Router)
	}
}
