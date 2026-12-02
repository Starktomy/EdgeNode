package router

import (
	"context"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	AgentVersion = "0.3.0"
	birdTimeout  = 5 * time.Second
)

// IfaceRate holds per-interface rx/tx bits per second.
type IfaceRate struct {
	RxBps float64 `json:"rx_bps"`
	TxBps float64 `json:"tx_bps"`
}

// Observation is one telemetry report sent by the router role.
type Observation struct {
	AgentVersion             string               `json:"agent_version"`
	Demo                     bool                 `json:"demo,omitempty"`
	ManagementReachable      bool                 `json:"management_reachable"`
	BirdOK                   bool                 `json:"bird_ok"`
	CDNHealthy               *bool                `json:"cdn_healthy,omitempty"`
	MemAvailableBytes        int64                `json:"mem_available_bytes"`
	MemTotalBytes            int64                `json:"mem_total_bytes"`
	CPUPercent               float64              `json:"cpu_percent"`
	Load1                    float64              `json:"load1"`
	UptimeSeconds            float64              `json:"uptime_seconds"`
	FIBRoutes                int64                `json:"fib_routes"`
	BGPEstablished           int                  `json:"bgp_established"`
	BGPExpected              int                  `json:"bgp_expected"`
	RxBps                    float64              `json:"rx_bps"`
	TxBps                    float64              `json:"tx_bps"`
	Interfaces               map[string]IfaceRate `json:"interfaces"`
	SourceSnapshotAgeSeconds float64              `json:"source_snapshot_age_seconds"`
	Protocols                []ProtocolEntry      `json:"protocols"`
	OSPF                     []OSPFNeighbor       `json:"ospf"`
	BFD                      []BFDSession         `json:"bfd"`
}

// Collector samples host CPU/network deltas and BIRD state.
type Collector struct {
	demo       bool
	cdnHealthy func() *bool
	at         time.Time
	cpuBusy    uint64
	cpuAll     uint64
	ifaces     map[string][2]uint64
}

// NewCollector creates a Collector and takes its initial rate baseline.
func NewCollector(demo bool, cdnHealthy func() *bool) *Collector {
	c := &Collector{demo: demo, cdnHealthy: cdnHealthy}
	c.sample()
	return c
}

func (c *Collector) sample() (busy, all uint64, ifaces map[string][2]uint64, at time.Time) {
	busy, all = readCPUTimes("/proc/stat")
	ifaces = readNetDev("/proc/net/dev")
	at = time.Now()
	c.cpuBusy, c.cpuAll, c.ifaces, c.at = busy, all, ifaces, at
	return
}

// Collect gathers host and BIRD telemetry. Unreadable metrics stay zero/false (never healthy).
func (c *Collector) Collect(ctx context.Context) Observation {
	prevBusy, prevAll, prevIfaces, prevAt := c.cpuBusy, c.cpuAll, c.ifaces, c.at
	busy, all, ifaces, at := c.sample()

	obs := Observation{
		AgentVersion:        AgentVersion,
		ManagementReachable: true,
		Interfaces:          map[string]IfaceRate{},
	}
	if c.cdnHealthy != nil {
		obs.CDNHealthy = c.cdnHealthy()
	}
	obs.MemAvailableBytes, obs.MemTotalBytes = readMemInfo("/proc/meminfo")
	obs.FIBRoutes = readFIBRoutes("/proc/net/rt6_stats")
	obs.Load1, obs.UptimeSeconds = readLoadAndUptime("/proc/loadavg", "/proc/uptime")
	if all > prevAll && busy >= prevBusy {
		obs.CPUPercent = float64(busy-prevBusy) / float64(all-prevAll) * 100
	}
	if secs := at.Sub(prevAt).Seconds(); secs > 0 {
		for name, cur := range ifaces {
			prev, ok := prevIfaces[name]
			if !ok || cur[0] < prev[0] || cur[1] < prev[1] {
				continue
			}
			rate := IfaceRate{
				RxBps: float64(cur[0]-prev[0]) * 8 / secs,
				TxBps: float64(cur[1]-prev[1]) * 8 / secs,
			}
			obs.Interfaces[name] = rate
			if !isVirtualOrTunnelIface(name) {
				obs.RxBps += rate.RxBps
				obs.TxBps += rate.TxBps
			}
		}
	}

	output, err := runBirdc(ctx, "show", "protocols", "all")
	switch {
	case err == nil && len(output) > 0:
		obs.BirdOK = true
		obs.Protocols = ParseProtocols(string(output))
	case c.demo:
		obs.Demo, obs.BirdOK = true, true
		obs.Protocols = ParseProtocols(sampleProtocols)
	}
	if obs.BirdOK && !obs.Demo {
		if ospf, err := runBirdc(ctx, "show", "ospf", "neighbors"); err == nil {
			obs.OSPF = ParseNeighbors(string(ospf))
		}
		if bfd, err := runBirdc(ctx, "show", "bfd", "sessions"); err == nil {
			obs.BFD = ParseBFD(string(bfd))
		}
	}
	for _, p := range obs.Protocols {
		if p.Type == "BGP" && strings.HasPrefix(p.Name, "ibgp") {
			obs.BGPExpected++
			if p.Established {
				obs.BGPEstablished++
			}
		}
	}
	return obs
}

func runBirdc(parent context.Context, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(parent, birdTimeout)
	defer cancel()
	fullArgs := append([]string{"-r"}, args...)
	return exec.CommandContext(ctx, "birdc", fullArgs...).Output()
}

func isVirtualOrTunnelIface(name string) bool {
	for _, p := range []string{"bb_", "wg", "docker", "veth", "br-", "dummy", "virbr", "tun", "tap"} {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}

var meminfoRe = regexp.MustCompile(`(?m)^(MemAvailable|MemTotal):\s+(\d+) kB`)

func readMemInfo(path string) (available, total int64) {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, 0
	}
	for _, m := range meminfoRe.FindAllStringSubmatch(string(data), -1) {
		kb, _ := strconv.ParseInt(m[2], 10, 64)
		if m[1] == "MemAvailable" {
			available = kb * 1024
		} else {
			total = kb * 1024
		}
	}
	return available, total
}

func readCPUTimes(path string) (busy, all uint64) {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, 0
	}
	line, _, _ := strings.Cut(string(data), "\n")
	fields := strings.Fields(line)
	if len(fields) < 5 || fields[0] != "cpu" {
		return 0, 0
	}
	// /proc/stat includes guest/guest_nice in user/nice; cap at the first 8 columns
	// (user, nice, system, idle, iowait, irq, softirq, steal) to avoid double counting.
	cols := fields[1:]
	if len(cols) > 8 {
		cols = cols[:8]
	}
	for i, f := range cols {
		v, _ := strconv.ParseUint(f, 10, 64)
		all += v
		if i != 3 && i != 4 {
			busy += v
		}
	}
	return busy, all
}

func readNetDev(path string) map[string][2]uint64 {
	out := map[string][2]uint64{}
	data, err := os.ReadFile(path)
	if err != nil {
		return out
	}
	for _, line := range strings.Split(string(data), "\n") {
		name, rest, ok := strings.Cut(line, ":")
		name = strings.TrimSpace(name)
		if !ok || name == "lo" {
			continue
		}
		f := strings.Fields(rest)
		if len(f) < 9 {
			continue
		}
		rx, _ := strconv.ParseUint(f[0], 10, 64)
		tx, _ := strconv.ParseUint(f[8], 10, 64)
		out[name] = [2]uint64{rx, tx}
	}
	return out
}

func readLoadAndUptime(loadPath, uptimePath string) (load1, uptime float64) {
	if data, err := os.ReadFile(loadPath); err == nil {
		if f := strings.Fields(string(data)); len(f) > 0 {
			load1, _ = strconv.ParseFloat(f[0], 64)
		}
	}
	if data, err := os.ReadFile(uptimePath); err == nil {
		if f := strings.Fields(string(data)); len(f) > 0 {
			uptime, _ = strconv.ParseFloat(f[0], 64)
		}
	}
	return load1, uptime
}

func readFIBRoutes(path string) int64 {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	fields := strings.Fields(string(data))
	if len(fields) < 4 {
		return 0
	}
	v, _ := strconv.ParseInt(fields[3], 16, 64)
	return v
}

const sampleProtocols = `BIRD 2.0.12 ready.
device1    Device     ---        up     2026-11-07 10:00:00
transit_v6 BGP        ---        up     2026-11-07 10:00:02  Established
  BGP state:          Established
    Neighbor address: 2001:db8:ff::1
    Neighbor AS:      65010
    Routes:         251000 imported, 3 exported
ibgp_core_lasvegas BGP ---       up     2026-11-07 10:00:03  Established
  BGP state:          Established
ibgp_core_dartnode BGP ---       up     2026-11-07 10:00:03  Established
  BGP state:          Established
backbone_igp OSPF     backbone6  up     2026-11-07 10:00:04
`
