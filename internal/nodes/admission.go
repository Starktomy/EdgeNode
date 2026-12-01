// Copyright 2026 GoEdge. All rights reserved.

package nodes

import (
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync/atomic"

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
	admissionReady      atomic.Bool
)

func initAdmission() {
	shedFloorBytesCache = parseAdmissionSize(os.Getenv("EDGE_MEMORY_SHED_FLOOR"))
	maxInFlightCache = resolveMaxInFlight(os.Getenv("EDGE_MAX_INFLIGHT"), memutils.SystemMemoryBytes())
	admissionReady.Store(true)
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

// admitDecision is the pure admission rule. available/floor are bytes (0 available means
// "unknown" and never sheds); inflight is the count AFTER this request would be admitted.
func admitDecision(available, floor uint64, inflight, max int64) (ok bool, retryAfter int) {
	if floor > 0 && available > 0 && available < floor {
		return false, 1
	}
	if max > 0 && inflight > max {
		return false, 1
	}
	return true, 0
}

// admitRequest decides whether to serve a request. On rejection it writes the 503 and
// returns false; on acceptance it reserves an in-flight slot and returns true, and the
// caller must defer releaseRequest.
func admitRequest(w http.ResponseWriter) bool {
	if !admissionReady.Load() {
		initAdmission()
	}
	n := inFlightRequests.Add(1)
	ok, retryAfter := admitDecision(memutils.AvailableMemoryBytes(), shedFloorBytesCache, n, maxInFlightCache)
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

// parseAdmissionSize parses a size with an optional K/M/G(B/iB) suffix; 0 for empty/invalid.
func parseAdmissionSize(raw string) uint64 {
	raw = strings.TrimSpace(strings.ToUpper(raw))
	if raw == "" {
		return 0
	}
	var mul float64 = 1
	for _, u := range []struct {
		s string
		m float64
	}{{"KIB", 1 << 10}, {"MIB", 1 << 20}, {"GIB", 1 << 30}, {"KB", 1 << 10}, {"MB", 1 << 20}, {"GB", 1 << 30}, {"K", 1 << 10}, {"M", 1 << 20}, {"G", 1 << 30}, {"B", 1}} {
		if strings.HasSuffix(raw, u.s) {
			mul = u.m
			raw = strings.TrimSpace(strings.TrimSuffix(raw, u.s))
			break
		}
	}
	v, err := strconv.ParseFloat(raw, 64)
	if err != nil || v <= 0 {
		return 0
	}
	return uint64(v * mul)
}
