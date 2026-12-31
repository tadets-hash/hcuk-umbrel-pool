package web

import (
	"bufio"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// SystemHealthSample is one point in the sparkline ring buffer.
type SystemHealthSample struct {
	Timestamp int64   `json:"ts"`
	CPUPct    float64 `json:"cpu_pct"`
	MemPct    float64 `json:"mem_pct"`
	TempC     float64 `json:"temp_c,omitempty"`
}

// SystemHealthSnapshot is read directly from /proc, /sys, and statfs inside the container
// with zero Umbrel authentication or internal API calls.
type SystemHealthSnapshot struct {
	Available       bool                 `json:"available"`
	CPUPct          float64              `json:"cpu_pct"`
	Load1           float64              `json:"load_1"`
	Load5           float64              `json:"load_5"`
	Load15          float64              `json:"load_15"`
	MemTotalBytes   uint64               `json:"mem_total_bytes"`
	MemUsedBytes    uint64               `json:"mem_used_bytes"`
	MemFreeBytes    uint64               `json:"mem_free_bytes"`
	MemUsedPct      float64              `json:"mem_used_pct"`
	DiskPath        string               `json:"disk_path"`
	DiskTotalBytes  uint64               `json:"disk_total_bytes"`
	DiskUsedBytes   uint64               `json:"disk_used_bytes"`
	DiskFreeBytes   uint64               `json:"disk_free_bytes"`
	DiskUsedPct     float64              `json:"disk_used_pct"`
	HostUptimeSec   int64                `json:"host_uptime_sec"`
	CPUTempC        *float64             `json:"cpu_temp_c,omitempty"`
	GPUName         string               `json:"gpu_name,omitempty"`
	GPUBusyPct      *float64             `json:"gpu_busy_pct,omitempty"`
	GPUTempC        *float64             `json:"gpu_temp_c,omitempty"`
	History         []SystemHealthSample `json:"history"`
	CollectedAt     int64                `json:"collected_at"`
}

type systemHealthCollector struct {
	mu           sync.Mutex
	diskPath     string
	prevIdle     uint64
	prevTotal    uint64
	hasPrevCPU   bool
	latest       SystemHealthSnapshot
	history      []SystemHealthSample
	stopCh       chan struct{}
	started      bool
}

func newSystemHealthCollector(dataDir string) *systemHealthCollector {
	p := dataDir
	if p == "" {
		p = "/"
	}
	if _, err := os.Stat(p); err != nil {
		p = "/"
	}
	c := &systemHealthCollector{
		diskPath: p,
		history:  make([]SystemHealthSample, 0, 60),
		stopCh:   make(chan struct{}),
	}
	c.collectOnce()
	return c
}

func (c *systemHealthCollector) Start() {
	c.mu.Lock()
	if c.started {
		c.mu.Unlock()
		return
	}
	c.started = true
	c.mu.Unlock()

	go func() {
		tick := time.NewTicker(10 * time.Second)
		defer tick.Stop()
		for {
			select {
			case <-c.stopCh:
				return
			case <-tick.C:
				c.collectOnce()
			}
		}
	}()
}

func (c *systemHealthCollector) Stop() {
	c.mu.Lock()
	if c.started {
		close(c.stopCh)
		c.started = false
	}
	c.mu.Unlock()
}

func (c *systemHealthCollector) Snapshot() SystemHealthSnapshot {
	c.mu.Lock()
	defer c.mu.Unlock()
	snap := c.latest
	snap.History = make([]SystemHealthSample, len(c.history))
	copy(snap.History, c.history)
	return snap
}

func (c *systemHealthCollector) collectOnce() {
	now := time.Now().UTC()
	snap := SystemHealthSnapshot{
		Available:   true,
		DiskPath:    c.diskPath,
		CollectedAt: now.Unix(),
	}

	// CPU % from /proc/stat
	if idle, total, ok := readProcStatCPU(); ok {
		c.mu.Lock()
		if c.hasPrevCPU && total > c.prevTotal {
			dTotal := float64(total - c.prevTotal)
			dIdle := float64(idle - c.prevIdle)
			pct := (1.0 - dIdle/dTotal) * 100.0
			if pct < 0 {
				pct = 0
			}
			if pct > 100 {
				pct = 100
			}
			snap.CPUPct = pct
		}
		c.prevIdle = idle
		c.prevTotal = total
		c.hasPrevCPU = true
		c.mu.Unlock()
	}

	// Load average from /proc/loadavg
	if l1, l5, l15, ok := readProcLoadAvg(); ok {
		snap.Load1, snap.Load5, snap.Load15 = l1, l5, l15
	}

	// Memory from /proc/meminfo
	if total, free, ok := readProcMemInfo(); ok && total > 0 {
		snap.MemTotalBytes = total
		snap.MemFreeBytes = free
		if total >= free {
			snap.MemUsedBytes = total - free
		}
		snap.MemUsedPct = float64(snap.MemUsedBytes) / float64(total) * 100.0
	}

	// Storage from statfs (no df subprocess needed)
	var st syscall.Statfs_t
	if err := syscall.Statfs(c.diskPath, &st); err == nil && st.Blocks > 0 {
		bsize := uint64(st.Bsize)
		total := st.Blocks * bsize
		free := st.Bavail * bsize
		used := uint64(0)
		if total >= st.Bfree*bsize {
			used = total - st.Bfree*bsize
		}
		snap.DiskTotalBytes = total
		snap.DiskUsedBytes = used
		snap.DiskFreeBytes = free
		snap.DiskUsedPct = float64(used) / float64(total) * 100.0
	}

	// Host uptime from /proc/uptime
	if up, ok := readProcUptime(); ok {
		snap.HostUptimeSec = up
	}

	// CPU temperature where readable from /sys/class/thermal
	if tempC, ok := readCPUTempC(); ok {
		t := tempC
		snap.CPUTempC = &t
	}

	// Optional GPU telemetry ONLY if a GPU is actually present
	if name, busy, temp, ok := readOptionalGPU(); ok {
		snap.GPUName = name
		if busy >= 0 {
			b := busy
			snap.GPUBusyPct = &b
		}
		if temp > 0 {
			t := temp
			snap.GPUTempC = &t
		}
	}

	sample := SystemHealthSample{
		Timestamp: now.Unix(),
		CPUPct:    snap.CPUPct,
		MemPct:    snap.MemUsedPct,
	}
	if snap.CPUTempC != nil {
		sample.TempC = *snap.CPUTempC
	}

	c.mu.Lock()
	c.latest = snap
	c.history = append(c.history, sample)
	if len(c.history) > 60 {
		c.history = c.history[len(c.history)-60:]
	}
	c.mu.Unlock()
}

func readProcStatCPU() (idle uint64, total uint64, ok bool) {
	f, err := os.Open("/proc/stat")
	if err != nil {
		return 0, 0, false
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	if !sc.Scan() {
		return 0, 0, false
	}
	fields := strings.Fields(sc.Text())
	if len(fields) < 5 || fields[0] != "cpu" {
		return 0, 0, false
	}
	var vals []uint64
	for _, s := range fields[1:] {
		v, err := strconv.ParseUint(s, 10, 64)
		if err != nil {
			continue
		}
		vals = append(vals, v)
		total += v
	}
	if len(vals) < 4 {
		return 0, 0, false
	}
	idle = vals[3]
	if len(vals) > 4 {
		idle += vals[4] // iowait
	}
	return idle, total, true
}

func readProcLoadAvg() (l1, l5, l15 float64, ok bool) {
	b, err := os.ReadFile("/proc/loadavg")
	if err != nil {
		return 0, 0, 0, false
	}
	fields := strings.Fields(string(b))
	if len(fields) < 3 {
		return 0, 0, 0, false
	}
	l1, err1 := strconv.ParseFloat(fields[0], 64)
	l5, err2 := strconv.ParseFloat(fields[1], 64)
	l15, err3 := strconv.ParseFloat(fields[2], 64)
	if err1 != nil || err2 != nil || err3 != nil {
		return 0, 0, 0, false
	}
	return l1, l5, l15, true
}

func readProcMemInfo() (totalBytes, availBytes uint64, ok bool) {
	f, err := os.Open("/proc/meminfo")
	if err != nil {
		return 0, 0, false
	}
	defer f.Close()
	var totalKB, availKB, freeKB uint64
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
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
			totalKB = v
		case "MemAvailable:":
			availKB = v
		case "MemFree:":
			freeKB = v
		}
	}
	if totalKB == 0 {
		return 0, 0, false
	}
	if availKB == 0 {
		availKB = freeKB
	}
	return totalKB * 1024, availKB * 1024, true
}

func readProcUptime() (int64, bool) {
	b, err := os.ReadFile("/proc/uptime")
	if err != nil {
		return 0, false
	}
	fields := strings.Fields(string(b))
	if len(fields) == 0 {
		return 0, false
	}
	sec, err := strconv.ParseFloat(fields[0], 64)
	if err != nil {
		return 0, false
	}
	return int64(sec), true
}

func readCPUTempC() (float64, bool) {
	zones, _ := filepath.Glob("/sys/class/thermal/thermal_zone*")
	var fallback float64
	var hasFallback bool
	for _, z := range zones {
		tb, err := os.ReadFile(filepath.Join(z, "temp"))
		if err != nil {
			continue
		}
		raw, err := strconv.ParseFloat(strings.TrimSpace(string(tb)), 64)
		if err != nil || raw <= 0 {
			continue
		}
		c := raw
		if c > 1000 {
			c = c / 1000.0
		}
		if c < 5 || c > 130 {
			continue
		}
		typeB, _ := os.ReadFile(filepath.Join(z, "type"))
		tname := strings.ToLower(strings.TrimSpace(string(typeB)))
		if strings.Contains(tname, "x86_pkg") || strings.Contains(tname, "cpu") || strings.Contains(tname, "k10temp") || strings.Contains(tname, "soc") {
			return c, true
		}
		if !hasFallback {
			fallback = c
			hasFallback = true
		}
	}
	return fallback, hasFallback
}

func readOptionalGPU() (name string, busyPct float64, tempC float64, ok bool) {
	busyPct = -1
	cards, _ := filepath.Glob("/sys/class/drm/card[0-9]/device/gpu_busy_percent")
	for _, p := range cards {
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		v, err := strconv.ParseFloat(strings.TrimSpace(string(b)), 64)
		if err != nil {
			continue
		}
		devDir := filepath.Dir(p)
		name = "GPU"
		if vb, err := os.ReadFile(filepath.Join(devDir, "vendor")); err == nil {
			switch strings.ToLower(strings.TrimSpace(string(vb))) {
			case "0x1002":
				name = "AMD GPU"
			case "0x8086":
				name = "Intel GPU"
			case "0x10de":
				name = "NVIDIA GPU"
			}
		}
		busyPct = v
		return name, busyPct, 0, true
	}
	return "", -1, 0, false
}
