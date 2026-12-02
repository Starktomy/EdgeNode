// Copyright 2026 GoEdge. All rights reserved.

package nodes

import (
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/TeaOSLab/EdgeCommon/pkg/healthcheck"
	"github.com/TeaOSLab/EdgeCommon/pkg/nodeconfigs"
	"github.com/TeaOSLab/EdgeCommon/pkg/serverconfigs"
	memutils "github.com/TeaOSLab/EdgeNode/internal/utils/mem"
)

// Admission control protects a memory-constrained node (and any co-tenant on the same
// host, such as a BIRD process holding an IPv6 full table) from being pushed into OOM by
// a traffic surge. Under real memory pressure new requests are shed with 503 + Retry-After
// while in-flight requests continue; a budget-derived in-flight ceiling is a backstop
// against a connection flood. Both are tuned so that a normal, unconstrained node never
// sheds: the ceiling auto-sizes very generously from the memory budget, and the pressure
// shed is off unless an operator sets a floor.
//
// Config (environment, read once):
//
//	EDGE_MEMORY_SHED_FLOOR   size (e.g. "48MB"); shed new requests while available memory
//	                         is below this. Default 0 = disabled.
//	EDGE_MAX_INFLIGHT        max concurrent in-flight requests; "off" disables the cap, a
//	                         positive integer sets it explicitly, 0/unset auto-derives it
//	                         from the memory budget.

const inflightBytesPerRequest = 128 << 10 // conservative per-request working-set estimate
const minAutoInflight = 256

var inFlightRequests atomic.Int64

var (
	shedFloorBytesCache uint64
	maxInFlightCache    int64
	admissionOnce       sync.Once
)

func initAdmission() {
	shedFloorBytesCache = parseAdmissionSize(os.Getenv("EDGE_MEMORY_SHED_FLOOR"))
	maxInFlightCache = resolveMaxInFlight(os.Getenv("EDGE_MAX_INFLIGHT"), memutils.SystemMemoryBytes())
}

// resolveMaxInFlight turns the env value and memory budget into an in-flight ceiling.
// "off" => 0 (disabled); a positive integer => that value; otherwise auto = budget /
// per-request estimate, floored at minAutoInflight so tiny budgets still serve traffic.
func resolveMaxInFlight(env string, budgetBytes uint64) int64 {
	env = strings.TrimSpace(strings.ToLower(env))
	if env == "off" || env == "-1" {
		return 0
	}
	if env != "" {
		if v, err := strconv.ParseInt(env, 10, 64); err == nil && v > 0 {
			return v
		}
	}
	if budgetBytes == 0 {
		return 0 // unknown budget: no cap rather than a wrong one
	}
	auto := int64(budgetBytes / inflightBytesPerRequest)
	if auto < minAutoInflight {
		auto = minAutoInflight
	}
	return auto
}

// admitDecision is the pure admission rule. availableKnown distinguishes an unknown memory
// reading (never sheds on floor) from genuine 0 available bytes (must shed when floor > 0);
// inflight is the count AFTER this request would be admitted.
func admitDecision(available uint64, availableKnown bool, floor uint64, inflight, max int64) (ok bool, retryAfter int) {
	if floor > 0 && availableKnown && available < floor {
		return false, 1
	}
	if max > 0 && inflight > max {
		return false, 1
	}
	return true, 0
}

// isValidHealthProbe verifies signed control-plane health checks without consuming the
// replay token or removing the header, so downstream HTTPRequest.doHealthCheck still validates it.
func isValidHealthProbe(rawReq *http.Request, nodeConfig *nodeconfigs.NodeConfig) bool {
	if rawReq == nil || nodeConfig == nil {
		return false
	}
	key := rawReq.Header.Get(serverconfigs.HealthCheckHeaderName)
	if key == "" {
		return false
	}
	_, _, err := healthcheck.Verify(key, nodeConfig.NodeId, nodeConfig.Secret, rawReq)
	return err == nil
}

// admitRequest decides whether to serve a request. On rejection it writes the 503 and
// returns false; on acceptance it reserves an in-flight slot and returns true, and the
// caller must defer releaseRequest.
func admitRequest(w http.ResponseWriter) bool {
	admissionOnce.Do(initAdmission)
	avail, known := memutils.AvailableMemoryStatus()
	if shedFloorBytesCache > 0 && (!known || avail < shedFloorBytesCache*2) {
		memutils.RefreshIfStale(time.Second)
		avail, known = memutils.AvailableMemoryStatus()
	}
	n := inFlightRequests.Add(1)
	ok, retryAfter := admitDecision(avail, known, shedFloorBytesCache, n, maxInFlightCache)
	if !ok {
		inFlightRequests.Add(-1)
		w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
		http.Error(w, "Server busy", http.StatusServiceUnavailable)
		return false
	}
	return true
}

func releaseRequest() {
	inFlightRequests.Add(-1)
}

// parseAdmissionSize parses a size with an optional K/M/G(B/iB) suffix; 0 for empty/invalid/non-finite.
func parseAdmissionSize(raw string) uint64 {
	return memutils.ParseSizeBytes(raw)
}
