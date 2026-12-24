package utils

import (
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
)

type HostMetrics struct {
	CPUPercent    float64 `json:"cpu_percent"`
	MemPercent    float64 `json:"mem_percent"`
	MemUsed       int64   `json:"mem_used"`
	MemTotal      int64   `json:"mem_total"`
	DiskPercent   float64 `json:"disk_percent"`
	DiskUsed      int64   `json:"disk_used"`
	DiskTotal     int64   `json:"disk_total"`
	UptimeSeconds int64   `json:"uptime_seconds"`
	CPUModel      string  `json:"cpu_model"`
	Kernel        string  `json:"kernel"`
	Cores         int     `json:"cores"`
}

var (
	cpuMu      sync.Mutex
	prevIdle   uint64
	prevTotal  uint64
	cpuModel   string
	kernelVer  string
	staticOnce sync.Once
)

func readCPUStat() (idle, total uint64) {
	data, err := os.ReadFile("/proc/stat")
	if err != nil {
		return 0, 0
	}
	for _, line := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(line, "cpu ") {
			fields := strings.Fields(line)[1:]
			for i, f := range fields {
				n, _ := strconv.ParseUint(f, 10, 64)
				total += n
				if i == 3 || i == 4 { // idle + iowait
					idle += n
				}
			}
			return idle, total
		}
	}
	return 0, 0
}

func cpuPercent() float64 {
	idle, total := readCPUStat()
	cpuMu.Lock()
	defer cpuMu.Unlock()
	pct := 0.0
	if prevTotal > 0 && total > prevTotal {
		dTotal := float64(total - prevTotal)
		dIdle := float64(idle - prevIdle)
		pct = (1 - dIdle/dTotal) * 100
	} else if total > 0 {
		pct = (1 - float64(idle)/float64(total)) * 100
	}
	prevIdle, prevTotal = idle, total
	if pct < 0 {
		pct = 0
	}
	if pct > 100 {
		pct = 100
	}
	return pct
}

func loadStatic() {
	if data, err := os.ReadFile("/proc/cpuinfo"); err == nil {
		for _, line := range strings.Split(string(data), "\n") {
			if strings.HasPrefix(line, "model name") {
				if parts := strings.SplitN(line, ":", 2); len(parts) == 2 {
					cpuModel = strings.TrimSpace(parts[1])
				}
				break
			}
		}
	}
	if data, err := os.ReadFile("/proc/sys/kernel/osrelease"); err == nil {
		kernelVer = strings.TrimSpace(string(data))
	}
}

// ReadHostMetrics reads live host metrics from /proc and statfs("/").
func ReadHostMetrics() HostMetrics {
	staticOnce.Do(loadStatic)
	m := HostMetrics{CPUModel: cpuModel, Kernel: kernelVer, Cores: runtime.NumCPU()}
	m.CPUPercent = cpuPercent()

	if data, err := os.ReadFile("/proc/meminfo"); err == nil {
		var total, avail int64
		for _, line := range strings.Split(string(data), "\n") {
			fields := strings.Fields(line)
			if len(fields) >= 2 {
				n, _ := strconv.ParseInt(fields[1], 10, 64) // KiB
				switch fields[0] {
				case "MemTotal:":
					total = n * 1024
				case "MemAvailable:":
					avail = n * 1024
				}
			}
		}
		m.MemTotal = total
		m.MemUsed = total - avail
		if total > 0 {
			m.MemPercent = float64(m.MemUsed) / float64(total) * 100
		}
	}

	var st syscall.Statfs_t
	if err := syscall.Statfs("/", &st); err == nil {
		m.DiskTotal = int64(st.Blocks) * int64(st.Bsize)
		free := int64(st.Bavail) * int64(st.Bsize)
		m.DiskUsed = m.DiskTotal - free
		if m.DiskTotal > 0 {
			m.DiskPercent = float64(m.DiskUsed) / float64(m.DiskTotal) * 100
		}
	}

	if data, err := os.ReadFile("/proc/uptime"); err == nil {
		fields := strings.Fields(string(data))
		if len(fields) > 0 {
			f, _ := strconv.ParseFloat(fields[0], 64)
			m.UptimeSeconds = int64(f)
		}
	}
	return m
}
