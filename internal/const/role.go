package teaconst

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/iwind/TeaGo/Tea"
)

const (
	RoleEdge   = "edge"
	RoleRouter = "router"
	RoleBoth   = "both"
)

var (
	NodeRole      string
	HasEdgeRole   bool
	HasRouterRole bool
	SockName      string
)

func init() {
	// Ensure role fields are populated even if init order changes, though vars.go
	// also calls initStartupContext() during package var initialization.
	initStartupContext()
}

var startupInitDone bool

func initStartupContext() {
	if startupInitDone {
		return
	}
	startupInitDone = true

	var cfgYAML []byte
	for _, path := range []string{Tea.ConfigFile("api_node.yaml"), defaultAPIConfigPath()} {
		if path == "" {
			continue
		}
		if data, err := os.ReadFile(path); err == nil {
			cfgYAML = data
			break
		}
	}

	NodeRole, SockName = resolveStartupConfig(os.Args[1:], os.Getenv("EDGE_NODE_ROLE"), os.Getenv("EDGE_NODE_SOCK"), cfgYAML)
	HasEdgeRole = NodeRole == RoleEdge || NodeRole == RoleBoth
	HasRouterRole = NodeRole == RoleRouter || NodeRole == RoleBoth
}

func defaultAPIConfigPath() string {
	exe, err := os.Executable()
	if err != nil || exe == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(filepath.Dir(exe)), "configs", "api_node.yaml")
}

// NormalizeRole normalizes a role string to edge|router|both, defaulting to edge.
func NormalizeRole(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case RoleRouter:
		return RoleRouter
	case RoleBoth:
		return RoleBoth
	default:
		return RoleEdge
	}
}

func resolveStartupConfig(args []string, envRole, envSock string, apiConfigYAML []byte) (role string, sock string) {
	flagRole, flagSock, _ := SplitStartupFlags(args)

	rawRole := flagRole
	if rawRole == "" {
		rawRole = envRole
	}
	if rawRole == "" && len(apiConfigYAML) > 0 {
		rawRole = peekYAMLRole(apiConfigYAML)
	}
	role = NormalizeRole(rawRole)

	sock = strings.TrimSpace(flagSock)
	if sock == "" {
		sock = strings.TrimSpace(envSock)
	}
	if sock == "" {
		if role == RoleRouter {
			sock = ProcessName + "-router"
		} else {
			sock = ProcessName
		}
	}
	return role, sock
}

func peekYAMLRole(data []byte) string {
	for _, line := range strings.Split(string(data), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if strings.HasPrefix(trimmed, "role:") {
			val := strings.TrimSpace(strings.TrimPrefix(trimmed, "role:"))
			val = strings.Trim(val, `"'`)
			return val
		}
	}
	return ""
}

// SplitStartupFlags extracts leading/global --role and --sock options without interfering
// with subcommand flags, returning the remaining positional/command arguments.
func SplitStartupFlags(args []string) (role, sock string, rest []string) {
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case strings.HasPrefix(a, "--role="):
			role = strings.TrimPrefix(a, "--role=")
		case a == "--role" && i+1 < len(args):
			i++
			role = args[i]
		case strings.HasPrefix(a, "--sock="):
			sock = strings.TrimPrefix(a, "--sock=")
		case a == "--sock" && i+1 < len(args):
			i++
			sock = args[i]
		default:
			rest = append(rest, a)
		}
	}
	return role, sock, rest
}
