package main

import (
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

// systemTelemetry is a best-effort snapshot of host resource usage read from
// /proc. On platforms without /proc (e.g. development on Windows) the values
// stay at zero instead of failing the agent.
type systemTelemetry struct {
	CPUPercent float64
	LoadAvg    float64
	MemPercent float64
	NetMbps    float64
	MaxStreams int
}

type telemetryCollector struct {
	mu         sync.Mutex
	maxStreams int

	hasCPU    bool
	prevIdle  uint64
	prevTotal uint64

	hasNet    bool
	prevRx    uint64
	prevTx    uint64
	prevNetAt time.Time
}

func newTelemetryCollector() *telemetryCollector {
	return &telemetryCollector{maxStreams: envInt("MAX_STREAMS", 0)}
}

func (c *telemetryCollector) sample(now time.Time) systemTelemetry {
	c.mu.Lock()
	defer c.mu.Unlock()

	out := systemTelemetry{MaxStreams: c.maxStreams}

	if raw, err := os.ReadFile("/proc/stat"); err == nil {
		if idle, total, ok := parseProcStat(string(raw)); ok {
			if c.hasCPU && total > c.prevTotal {
				dTotal := total - c.prevTotal
				dIdle := uint64(0)
				if idle > c.prevIdle {
					dIdle = idle - c.prevIdle
				}
				if dTotal > 0 {
					busy := float64(dTotal-dIdle) / float64(dTotal) * 100
					out.CPUPercent = clampPercent(busy)
				}
			}
			c.prevIdle, c.prevTotal, c.hasCPU = idle, total, true
		}
	}

	if raw, err := os.ReadFile("/proc/loadavg"); err == nil {
		out.LoadAvg = parseLoadavg(string(raw))
	}

	if raw, err := os.ReadFile("/proc/meminfo"); err == nil {
		out.MemPercent = parseMeminfo(string(raw))
	}

	if raw, err := os.ReadFile("/proc/net/dev"); err == nil {
		if rx, tx, ok := parseNetDev(string(raw)); ok {
			if c.hasNet {
				dt := now.Sub(c.prevNetAt).Seconds()
				if dt > 0.05 && rx >= c.prevRx && tx >= c.prevTx {
					bytes := float64((rx - c.prevRx) + (tx - c.prevTx))
					out.NetMbps = bytes * 8 / dt / 1e6
				}
			}
			c.prevRx, c.prevTx, c.prevNetAt, c.hasNet = rx, tx, now, true
		}
	}

	return out
}

func clampPercent(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 100 {
		return 100
	}
	return v
}

// parseProcStat parses the aggregate "cpu" line of /proc/stat.
func parseProcStat(content string) (idle, total uint64, ok bool) {
	for _, line := range strings.Split(content, "\n") {
		if !strings.HasPrefix(line, "cpu ") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 5 {
			return 0, 0, false
		}
		for i, f := range fields[1:] {
			v, err := strconv.ParseUint(f, 10, 64)
			if err != nil {
				continue
			}
			total += v
			if i == 3 || i == 4 { // idle + iowait
				idle += v
			}
		}
		return idle, total, total > 0
	}
	return 0, 0, false
}

func parseLoadavg(content string) float64 {
	fields := strings.Fields(content)
	if len(fields) == 0 {
		return 0
	}
	v, err := strconv.ParseFloat(fields[0], 64)
	if err != nil || v < 0 {
		return 0
	}
	return v
}

func parseMeminfo(content string) float64 {
	var total, available, free, buffers, cached uint64
	for _, line := range strings.Split(content, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		v, err := strconv.ParseUint(fields[1], 10, 64)
		if err != nil {
			continue
		}
		switch fields[0] {
		case "MemTotal:":
			total = v
		case "MemAvailable:":
			available = v
		case "MemFree:":
			free = v
		case "Buffers:":
			buffers = v
		case "Cached:":
			cached = v
		}
	}
	if total == 0 {
		return 0
	}
	if available == 0 {
		available = free + buffers + cached
	}
	if available >= total {
		return 0
	}
	return clampPercent(float64(total-available) / float64(total) * 100)
}

func parseNetDev(content string) (rx, tx uint64, ok bool) {
	for _, line := range strings.Split(content, "\n") {
		name, rest, found := strings.Cut(line, ":")
		if !found {
			continue
		}
		name = strings.TrimSpace(name)
		if name == "" || name == "lo" {
			continue
		}
		fields := strings.Fields(rest)
		if len(fields) < 9 {
			continue
		}
		r, err1 := strconv.ParseUint(fields[0], 10, 64)
		t, err2 := strconv.ParseUint(fields[8], 10, 64)
		if err1 != nil || err2 != nil {
			continue
		}
		rx += r
		tx += t
		ok = true
	}
	return rx, tx, ok
}
