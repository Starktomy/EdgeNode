// Copyright 2021 GoEdge goedge.cdn@gmail.com. All rights reserved.

package teaconst

import (
	"os"
	"strings"

	"github.com/TeaOSLab/EdgeCommon/pkg/nodeconfigs"
)

var (
	// 流量统计

	InTrafficBytes  = uint64(0)
	OutTrafficBytes = uint64(0)

	NodeId       int64 = 0
	NodeIdString       = ""

	// IsMainProcess is true when running the long-lived daemon (any role).
	IsMainProcess = checkMainProcess()
	// IsMain is true only for the CDN edge daemon (edge or both roles), gating CDN init() hooks.
	IsMain = IsMainProcess && HasEdgeRole

	// Is301 是否 301 节点
	Is301 = false

	// BypassMobile 是否过移动
	BypassMobile int32 = 0

	GlobalProductName = nodeconfigs.DefaultProductName

	IsQuiting    = false // 是否正在退出
	EnableDBStat = false // 是否开启本地数据库统计
)

func checkMainProcess() bool {
	initStartupContext()
	_, _, rest := SplitStartupFlags(os.Args[1:])
	if len(rest) == 0 || rest[0] == "pprof" {
		return true
	}
	exe, _ := os.Executable()
	return strings.HasSuffix(exe, ".test") ||
		strings.HasSuffix(exe, ".test.exe") ||
		strings.Contains(exe, "___")
}
