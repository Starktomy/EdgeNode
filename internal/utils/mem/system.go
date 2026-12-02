// Copyright 2021 GoEdge goedge.cdn@gmail.com. All rights reserved.

package memutils

import (
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	teaconst "github.com/TeaOSLab/EdgeNode/internal/const"
	"github.com/TeaOSLab/EdgeNode/internal/utils/goman"
	"github.com/shirou/gopsutil/v3/mem"
)

// minBudgetBytes is the smallest memory budget EdgeNode will operate against after a
// co-tenant reservation; an over-large reservation is clamped to keep at least this much.
const minBudgetBytes = 128 << 20

type memorySnapshot struct {
	totalBytes     uint64
	availableBytes uint64
	known          bool
}

// Readers only load an immutable snapshot; procfs/cgroup reads run at startup
// and on the background timer, never on a request's cached getter path.
type memoryMonitor struct {
	once        sync.Once
	state       atomic.Pointer[memorySnapshot]
	refreshMu   sync.Mutex
	lastRefresh atomic.Int64
	readMemory  func() (memorySnapshot, error)
	applyLimit  func(uint64)
}

var systemMemory = memoryMonitor{
	readMemory: readSystemMemory,
	applyLimit: setMaxMemory,
}

func (m *memoryMonitor) snapshot() *memorySnapshot {
	m.once.Do(m.refresh)
	return m.state.Load()
}

func (m *memoryMonitor) refresh() {
	m.refreshMu.Lock()
	defer m.refreshMu.Unlock()
	m.refreshLocked()
}

func (m *memoryMonitor) refreshIfStale(maxAge time.Duration) {
	if maxAge <= 0 {
		return
	}
	now := time.Now().UnixNano()
	if last := m.lastRefresh.Load(); last > 0 && now-last < maxAge.Nanoseconds() {
		return
	}
	if !m.refreshMu.TryLock() {
		return
	}
	defer m.refreshMu.Unlock()
	if last := m.lastRefresh.Load(); last > 0 && time.Now().UnixNano()-last < maxAge.Nanoseconds() {
		return
	}
	m.refreshLocked()
}

func (m *memoryMonitor) refreshLocked() {
	stat, err := m.readMemory()
	m.lastRefresh.Store(time.Now().UnixNano())
	if err != nil || stat.totalBytes == 0 {
		// Retain a previous valid budget on transient host-stat failures. An
		// unknown initial budget must not set a zero-byte Go memory limit.
		if m.state.Load() == nil {
			m.state.Store(&memorySnapshot{})
		}
		return
	}
	stat.known = true
	if stat.availableBytes > stat.totalBytes {
		stat.availableBytes = stat.totalBytes
	}
	if m.applyLimit != nil {
		m.applyLimit(stat.totalBytes)
	}
	m.state.Store(&stat)
}

func readSystemMemory() (memorySnapshot, error) {
	stat, err := mem.VirtualMemory()
	if err != nil {
		return memorySnapshot{}, err
	}
	if stat.Total == 0 {
		return memorySnapshot{}, fmt.Errorf("system memory total is unavailable")
	}
	return applyReservation(effectiveMemory(memorySnapshot{
		totalBytes:     stat.Total,
		availableBytes: stat.Available,
		known:          true,
	})), nil
}

var reservedMemoryOnce sync.Once
var reservedMemoryCache uint64

// reservedMemoryBytes is the memory an operator has set aside for co-tenants on the same
// host — most importantly a BIRD process holding an IPv6 full table on a small node — via
// EDGE_RESERVED_MEMORY (e.g. "220MB", "0.2GB", or a byte count). Default 0.
func reservedMemoryBytes() uint64 {
	reservedMemoryOnce.Do(func() {
		reservedMemoryCache = parseSizeBytes(os.Getenv("EDGE_RESERVED_MEMORY"))
	})
	return reservedMemoryCache
}

// applyReservation subtracts the co-tenant reservation from a snapshot so that both the
// Go memory limit and every SystemMemory* sizing caller budget against what is actually
// available to EdgeNode, not the whole box. The reservation is clamped so the remaining
// budget never drops below minBudgetBytes.
func applyReservation(s memorySnapshot) memorySnapshot {
	return reserveBudget(s, reservedMemoryBytes())
}

func reserveBudget(s memorySnapshot, reserved uint64) memorySnapshot {
	if reserved == 0 || s.totalBytes == 0 {
		return s
	}
	var maxReserved uint64
	if s.totalBytes > minBudgetBytes {
		maxReserved = s.totalBytes - minBudgetBytes
	}
	if reserved > maxReserved {
		reserved = maxReserved
	}
	s.totalBytes -= reserved
	// Do NOT subtract reserved from s.availableBytes: MemAvailable (and cgroup headroom)
	// already reflects memory consumed by co-tenants such as BIRD.
	return s
}

// ParseSizeBytes parses a human size with an optional unit suffix (K/KB/KiB, M/MB/MiB,
// G/GB/GiB; bare numbers are bytes). It accepts a decimal value (e.g. "0.2GB") and returns
// 0 for an empty, negative, non-finite, overflowing, or unparseable input.
func ParseSizeBytes(raw string) uint64 {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0
	}
	upper := strings.ToUpper(raw)
	var multiplier float64 = 1
	for _, unit := range []struct {
		suffix string
		scale  float64
	}{
		{"KIB", 1 << 10}, {"MIB", 1 << 20}, {"GIB", 1 << 30},
		{"KB", 1 << 10}, {"MB", 1 << 20}, {"GB", 1 << 30},
		{"K", 1 << 10}, {"M", 1 << 20}, {"G", 1 << 30},
		{"B", 1},
	} {
		if strings.HasSuffix(upper, unit.suffix) {
			multiplier = unit.scale
			upper = strings.TrimSpace(strings.TrimSuffix(upper, unit.suffix))
			break
		}
	}
	value, err := strconv.ParseFloat(upper, 64)
	if err != nil || math.IsNaN(value) || math.IsInf(value, 0) || value <= 0 {
		return 0
	}
	scaled := value * multiplier
	if math.IsNaN(scaled) || math.IsInf(scaled, 0) || scaled >= float64(math.MaxUint64) {
		return 0
	}
	return uint64(scaled)
}

func parseSizeBytes(raw string) uint64 {
	return ParseSizeBytes(raw)
}

func init() {
	if !teaconst.IsMain {
		return
	}

	_ = SystemMemoryGB()

	goman.New(func() {
		var ticker = time.NewTicker(10 * time.Second)
		defer ticker.Stop()
		for range ticker.C {
			systemMemory.refresh()
		}
	})
}

// SystemMemoryGB 返回有效内存的整 GiB 数，兼容旧调用方，必须不小于 1。
// 小于 1 GiB 的精确资源预算请使用 SystemMemoryBytes。
func SystemMemoryGB() int {
	return memoryGB(systemMemory.snapshot().totalBytes)
}

func memoryGB(totalBytes uint64) int {
	if totalBytes < 1<<30 {
		return 1
	}
	return int(totalBytes >> 30)
}

// ScaleDownSubGiB scales a quantity that was computed from SystemMemoryGB (which floors
// to 1 GiB) down proportionally when the effective memory BUDGET is below 1 GiB, so small
// or heavily-reserved nodes size their caches/queues to their real budget instead of the
// 1 GiB floor. At or above 1 GiB (or when the budget is unknown) the value is returned
// unchanged, so normal nodes keep their current behavior exactly. The result is never
// below 1, so callers never size to zero.
func ScaleDownSubGiB(n int) int {
	return scaleDownSubGiB(n, systemMemory.snapshot().totalBytes)
}

func scaleDownSubGiB(n int, bytes uint64) int {
	if n <= 0 || bytes == 0 || bytes >= 1<<30 {
		return n
	}
	scaled := int(uint64(n) * bytes / (1 << 30))
	if scaled < 1 {
		scaled = 1
	}
	return scaled
}

// SystemMemoryBytes 返回宿主机与可见 cgroup 限额中的最小有效字节数。
// 无法初始化系统内存信息时返回 0，调用方应使用保守的回退预算。
func SystemMemoryBytes() uint64 {
	return systemMemory.snapshot().totalBytes
}

// AvailableMemoryGB 返回最近快照中的可用整 GiB 数，可以为 0。
func AvailableMemoryGB() int {
	return int(systemMemory.snapshot().availableBytes >> 30)
}

// AvailableMemoryBytes 返回最近快照中的可用字节数（可能为 0）。
// 需要区分“未知”与“0 可用”时请使用 AvailableMemoryStatus。
func AvailableMemoryBytes() uint64 {
	return systemMemory.snapshot().availableBytes
}

// AvailableMemoryStatus 返回最近快照中的可用字节数以及内存状态是否已成功初始化。
// 当 known=true 且 bytes=0 时表示内存已耗尽，而非“未知”。
func AvailableMemoryStatus() (bytes uint64, known bool) {
	snap := systemMemory.snapshot()
	return snap.availableBytes, snap.known
}

// RefreshIfStale triggers at most one synchronous refresh when the latest sample is older than maxAge.
func RefreshIfStale(maxAge time.Duration) {
	systemMemory.once.Do(systemMemory.refresh)
	systemMemory.refreshIfStale(maxAge)
}
