package router

import (
	"context"
	"encoding/json"
	"log"
	"os"
	"time"

	"github.com/TeaOSLab/EdgeCommon/pkg/rpc/pb"
	"github.com/TeaOSLab/EdgeNode/internal/configs"
	"github.com/TeaOSLab/EdgeNode/internal/rpc"
)

const minReportInterval = 5 * time.Second
const defaultReportInterval = 15 * time.Second

// Run runs the router telemetry reporting loop over the unified EdgeAPI gRPC client
// until ctx is cancelled.
func Run(ctx context.Context, client *rpc.RPCClient, cfg *configs.RouterConfig, cdnHealthy func() *bool) {
	interval := defaultReportInterval
	demo := os.Getenv("EDGE_AGENT_DEMO") == "1"
	if cfg != nil {
		if cfg.Demo {
			demo = true
		}
		if cfg.Interval != "" {
			if d, err := time.ParseDuration(cfg.Interval); err == nil {
				interval = d
			}
		}
	}
	if interval < minReportInterval {
		interval = minReportInterval
	}

	collector := NewCollector(demo, cdnHealthy)
	select {
	case <-ctx.Done():
		return
	case <-time.After(time.Second):
	}

	report := func() {
		obs := collector.Collect(ctx)
		raw, err := json.Marshal(obs)
		if err != nil {
			log.Printf("[ROUTER]marshal observation failed: %v", err)
			return
		}
		rpcCtx, cancel := context.WithTimeout(client.RouterContext(), 10*time.Second)
		defer cancel()
		if _, err := client.RouterAgentRPC.ReportRouterObservation(rpcCtx, &pb.ReportRouterObservationRequest{
			ObservationJSON: raw,
		}); err != nil {
			log.Printf("[ROUTER]report observation failed: %v", err)
			return
		}
	}

	report()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			report()
		}
	}
}
