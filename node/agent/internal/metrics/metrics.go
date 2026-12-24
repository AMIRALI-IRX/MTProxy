// Package metrics collects real host metrics from /proc and statfs.
// No value is ever fabricated: unreadable sources yield zero for that field.
package metrics

import (
	"bufio"
	"math"
	"os"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Snapshot is the heartbeat metrics payload.
type Snapshot struct {
	CPUPct        float64 `json:"cpu_pct"`
	RAMPct        float64 `json:"ram_pct"`
	RAMUsed       int64   `json:"ram_used"`
	RAMTotal      int64   `json:"ram_total"`
	DiskPct       float64 `json:"disk_pct"`
	DiskUsed      int64   `json:"disk_used"`
	DiskTotal     int64   `json:"disk_total"`
	NetIn         int64   `json:"net_in"`
	NetOut        int64   `json:"net_out"`
	UptimeSeconds int64   `json:"uptime_seconds"`
	Load1         float64 `json:"load1"`
}

// Collector keeps the previous /proc/stat sample so CPU% is a real
// interval measurement between heartbeats.
type Collector struct {
	procRoot string // overridable in tests
	mu       sync.Mutex
	prev     *cpuSample
}

func NewCollector() *Collector { return &Collector{procRoot: "/proc"} }

type cpuSample struct {
	total uint64
	idle  uint64
}

// Collect reads every metric source once.
func (c *Collector) Collect() Snapshot {
	c.mu.Lock()
	defer c.mu.Unlock()
	var s Snapshot
	s.CPUPct = c.cpuPct()
	if total, avail, ok := readMeminfo(c.procRoot + "/meminfo"); ok {
		s.RAMTotal = total
		s.RAMUsed = total - avail
		if total > 0 {
			s.RAMPct = round2(float64(s.RAMUsed) / float64(total) * 100)
		}
	}
	if used, total, ok := diskUsage("/"); ok {
		s.DiskUsed, s.DiskTotal = used, total
		if total > 0 {
			s.DiskPct = round2(float64(used) / float64(total) * 100)
		}
	}
	if in, out, ok := readNetDev(c.procRoot + "/net/dev"); ok {
		s.NetIn, s.NetOut = in, out
	}
	if up, ok := readUptime(c.procRoot + "/uptime"); ok {
		s.UptimeSeconds = up
	}
	if load, ok := readLoadavg(c.procRoot + "/loadavg"); ok {
		s.Load1 = load
	}
	return s
}

func (c *Collector) cpuPct() float64 {
	cur, ok := readProcStat(c.procRoot + "/stat")
	if !ok {
		return 0
	}
	if c.prev == nil {
		// First sample: take a short-interval second sample so the first
		// heartbeat already carries a real measurement.
		c.prev = &cur
		time.Sleep(250 * time.Millisecond)
		second, ok := readProcStat(c.procRoot + "/stat")
		if !ok {
			return 0
		}
		pct := cpuPctBetween(cur, second)
		c.prev = &second
		return pct
	}
	pct := cpuPctBetween(*c.prev, cur)
	c.prev = &cur
	return pct
}

func cpuPctBetween(prev, cur cpuSample) float64 {
	if cur.total <= prev.total || cur.idle < prev.idle {
		return 0
	}
	totalDelta := cur.total - prev.total
	idleDelta := cur.idle - prev.idle
	if idleDelta > totalDelta {
		return 0
	}
	busy := totalDelta - idleDelta
	return round2(float64(busy) / float64(totalDelta) * 100)
}

// readProcStat parses the aggregate "cpu" line of /proc/stat.
func readProcStat(path string) (cpuSample, bool) {
	f, err := os.Open(path)
	if err != nil {
		return cpuSample{}, false
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		if !strings.HasPrefix(line, "cpu ") {
			continue
		}
		return parseProcStatLine(line)
	}
	return cpuSample{}, false
}

// parseProcStatLine parses: cpu user nice system idle iowait irq softirq
// steal guest guest_nice. Idle = idle + iowait.
func parseProcStatLine(line string) (cpuSample, bool) {
	fields := strings.Fields(line)
	if len(fields) < 5 || fields[0] != "cpu" {
		return cpuSample{}, false
	}
	var s cpuSample
	for i, f := range fields[1:] {
		v, err := strconv.ParseUint(f, 10, 64)
		if err != nil {
			return cpuSample{}, false
		}
		// guest/guest_nice (fields 9/10) are already counted inside
		// user/nice; adding them again inflates total and understates
		// CPU% on virtualised hosts.
		if i < 8 {
			s.total += v
		}
		if i == 3 || i == 4 { // idle, iowait
			s.idle += v
		}
	}
	return s, true
}

// readMeminfo returns MemTotal and MemAvailable in bytes.
func readMeminfo(path string) (total, available int64, ok bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, 0, false
	}
	return parseMeminfo(string(data))
}

func parseMeminfo(content string) (total, available int64, ok bool) {
	var haveTotal, haveAvail bool
	for _, line := range strings.Split(content, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		kb, err := strconv.ParseInt(fields[1], 10, 64)
		if err != nil || kb < 0 || kb > math.MaxInt64/1024 {
			continue
		}
		switch fields[0] {
		case "MemTotal:":
			total, haveTotal = kb*1024, true
		case "MemAvailable:":
			available, haveAvail = kb*1024, true
		}
	}
	if !haveTotal {
		return 0, 0, false
	}
	if !haveAvail {
		available = 0
	}
	if available > total {
		available = total
	}
	return total, available, true
}

// readNetDev sums receive/transmit bytes over all non-loopback interfaces.
func readNetDev(path string) (in, out int64, ok bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, 0, false
	}
	return parseNetDev(string(data))
}

func parseNetDev(content string) (in, out int64, ok bool) {
	for _, line := range strings.Split(content, "\n") {
		idx := strings.Index(line, ":")
		if idx < 0 {
			continue
		}
		iface := strings.TrimSpace(line[:idx])
		if iface == "" || iface == "lo" {
			continue
		}
		fields := strings.Fields(line[idx+1:])
		// receive: bytes packets errs drop fifo frame compressed multicast
		// transmit: bytes packets errs drop fifo colls carrier compressed
		if len(fields) < 16 {
			continue
		}
		rx, err1 := strconv.ParseInt(fields[0], 10, 64)
		tx, err2 := strconv.ParseInt(fields[8], 10, 64)
		if err1 != nil || err2 != nil || rx < 0 || tx < 0 {
			continue
		}
		in += rx
		out += tx
		ok = true
	}
	return in, out, ok
}

func readUptime(path string) (int64, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, false
	}
	return parseUptime(string(data))
}

func parseUptime(content string) (int64, bool) {
	fields := strings.Fields(content)
	if len(fields) < 1 {
		return 0, false
	}
	secs, err := strconv.ParseFloat(fields[0], 64)
	if err != nil || math.IsNaN(secs) || math.IsInf(secs, 0) || secs < 0 {
		return 0, false
	}
	return int64(secs), true
}

func readLoadavg(path string) (float64, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, false
	}
	return parseLoadavg(string(data))
}

func parseLoadavg(content string) (float64, bool) {
	fields := strings.Fields(content)
	if len(fields) < 1 {
		return 0, false
	}
	v, err := strconv.ParseFloat(fields[0], 64)
	// NaN/Inf would make the whole heartbeat JSON unmarshalable.
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
		return 0, false
	}
	return v, true
}

// diskUsage returns used/total bytes for the filesystem holding path.
func diskUsage(path string) (used, total int64, ok bool) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		return 0, 0, false
	}
	bsize := int64(st.Bsize)
	if bsize <= 0 {
		return 0, 0, false
	}
	total = int64(st.Blocks) * bsize
	free := int64(st.Bavail) * bsize
	if total < 0 || free < 0 { // overflow on absurd filesystems
		return 0, 0, false
	}
	used = total - free
	if used < 0 {
		used = 0
	}
	return used, total, true
}

func round2(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return math.Round(v*100) / 100
}
