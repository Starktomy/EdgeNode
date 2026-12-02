package teaconst

import "testing"

func TestResolveStartupConfig(t *testing.T) {
	role, sock := resolveStartupConfig(nil, "", "", nil)
	if role != RoleEdge || sock != ProcessName {
		t.Fatalf("default got role=%q sock=%q", role, sock)
	}

	role, sock = resolveStartupConfig(nil, "", "", []byte("nodeId: x\nrole: router\n"))
	if role != RoleRouter || sock != ProcessName+"-router" {
		t.Fatalf("yaml router got role=%q sock=%q", role, sock)
	}

	role, sock = resolveStartupConfig(nil, "both", "", []byte("role: router\n"))
	if role != RoleBoth || sock != ProcessName {
		t.Fatalf("env override got role=%q sock=%q", role, sock)
	}

	role, sock = resolveStartupConfig([]string{"--role=router", "--sock", "custom-sock", "start"}, "edge", "", nil)
	if role != RoleRouter || sock != "custom-sock" {
		t.Fatalf("flag override got role=%q sock=%q", role, sock)
	}

	_, _, rest := SplitStartupFlags([]string{"--role=router", "--sock=s1", "start"})
	if len(rest) != 1 || rest[0] != "start" {
		t.Fatalf("SplitStartupFlags rest=%v", rest)
	}
}
