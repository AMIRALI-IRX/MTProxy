package metrics

import (
	"math"
	"os"
	"path/filepath"
	"testing"
)

func TestParseProcStatLine(t *testing.T) {
	// user nice system idle iowait irq softirq steal guest guest_nice
	s, ok := parseProcStatLine("cpu  100 10 50 800 40 0 0 0 0 0")
	if !ok {
		t.Fatal("parse failed")
	}
	if s.total != 1000 {
		t.Fatalf("total = %d, want 1000", s.total)
	}
	if s.idle != 840 { // idle + iowait
		t.Fatalf("idle = %d, want 840", s.idle)
	}
	if _, ok := parseProcStatLine("cpu0 1 2 3 4"); ok {
		t.Fatal("per-core line must not parse as aggregate")
	}
	if _, ok := parseProcStatLine("cpu a b c d"); ok {
		t.Fatal("non-numeric line must fail")
	}
}

func TestCPUPctBetween(t *testing.T) {
	prev := cpuSample{total: 1000, idle: 800}
	cur := cpuSample{total: 2000, idle: 1300} // 500 idle of 1000 -> 50% busy
	if got := cpuPctBetween(prev, cur); math.Abs(got-50) > 0.01 {
		t.Fatalf("cpu%% = %v, want 50", got)
	}
	if got := cpuPctBetween(cur, cur); got != 0 {
		t.Fatalf("no delta cpu%% = %v, want 0", got)
	}
}

func TestParseMeminfo(t *testing.T) {
	content := "MemTotal:       16384000 kB\nMemFree:         1024000 kB\nMemAvailable:    8192000 kB\n"
	total, avail, ok := parseMeminfo(content)
	if !ok {
		t.Fatal("parse failed")
	}
	if total != 16384000*1024 || avail != 8192000*1024 {
		t.Fatalf("total=%d avail=%d", total, avail)
	}
	if _, _, ok := parseMeminfo("nothing here\n"); ok {
		t.Fatal("missing MemTotal must fail")
	}
}

func TestParseNetDevExcludesLoopback(t *testing.T) {
	content := "Inter-|   Receive                                                |  Transmit\n" +
		" face |bytes    packets errs drop fifo frame compressed multicast|bytes    packets errs drop fifo colls carrier compressed\n" +
		"    lo: 5000 10 0 0 0 0 0 0 5000 10 0 0 0 0 0 0\n" +
		"  eth0: 100000 100 0 0 0 0 0 0 40000 50 0 0 0 0 0 0\n" +
		"  eth1: 200000 200 0 0 0 0 0 0 60000 60 0 0 0 0 0 0\n"
	in, out, ok := parseNetDev(content)
	if !ok {
		t.Fatal("parse failed")
	}
	if in != 300000 || out != 100000 {
		t.Fatalf("in=%d out=%d, want 300000/100000 (lo excluded)", in, out)
	}
}

func TestParseUptimeAndLoadavg(t *testing.T) {
	if up, ok := parseUptime("123456.78 98765.43\n"); !ok || up != 123456 {
		t.Fatalf("uptime = %d %v", up, ok)
	}
	if load, ok := parseLoadavg("0.42 0.35 0.28 1/234 5678\n"); !ok || math.Abs(load-0.42) > 1e-9 {
		t.Fatalf("load = %v %v", load, ok)
	}
	if _, ok := parseUptime("junk"); ok {
		t.Fatal("junk uptime must fail")
	}
}

// TestCollectAgainstFixtureProc exercises Collect() end to end on a fake
// /proc tree (disk still comes from the real statfs on /).
func TestCollectAgainstFixtureProc(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"stat":    "cpu  100 0 100 800 0 0 0 0 0 0\ncpu0 50 0 50 400 0 0 0 0 0 0\n",
		"meminfo": "MemTotal:       8192000 kB\nMemAvailable:   4096000 kB\n",
		"uptime":  "3600.50 7000.00\n",
		"loadavg": "1.25 0.50 0.25 2/300 999\n",
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(dir, "net"), 0o755); err != nil {
		t.Fatal(err)
	}
	netDev := "    lo: 1 1 0 0 0 0 0 0 1 1 0 0 0 0 0 0\n" +
		"  eth0: 12345 10 0 0 0 0 0 0 6789 10 0 0 0 0 0 0\n"
	if err := os.WriteFile(filepath.Join(dir, "net", "dev"), []byte(netDev), 0o644); err != nil {
		t.Fatal(err)
	}

	c := &Collector{procRoot: dir}
	s := c.Collect()
	if s.RAMTotal != 8192000*1024 || s.RAMUsed != 4096000*1024 {
		t.Fatalf("ram total=%d used=%d", s.RAMTotal, s.RAMUsed)
	}
	if math.Abs(s.RAMPct-50) > 0.01 {
		t.Fatalf("ram pct = %v", s.RAMPct)
	}
	if s.NetIn != 12345 || s.NetOut != 6789 {
		t.Fatalf("net in=%d out=%d", s.NetIn, s.NetOut)
	}
	if s.UptimeSeconds != 3600 || math.Abs(s.Load1-1.25) > 1e-9 {
		t.Fatalf("uptime=%d load=%v", s.UptimeSeconds, s.Load1)
	}
	if s.DiskTotal <= 0 || s.DiskUsed < 0 || s.DiskUsed > s.DiskTotal {
		t.Fatalf("disk total=%d used=%d", s.DiskTotal, s.DiskUsed)
	}
}

func TestGuestTimeNotDoubleCounted(t *testing.T) {
	// user includes guest: total must be sum of first 8 fields only.
	s, ok := parseProcStatLine("cpu  100 10 50 800 40 0 0 0 90 5")
	if !ok || s.total != 1000 {
		t.Fatalf("total=%d ok=%v, want 1000", s.total, ok)
	}
}

func TestNonFiniteAndNegativeRejected(t *testing.T) {
	if _, ok := parseLoadavg("NaN 0 0"); ok {
		t.Fatal("NaN load accepted")
	}
	if _, ok := parseUptime("-5 0"); ok {
		t.Fatal("negative uptime accepted")
	}
	in, out, _ := parseNetDev("  eth0: -100 1 0 0 0 0 0 0 -50 1 0 0 0 0 0 0\n")
	if in != 0 || out != 0 {
		t.Fatalf("negative net counters accepted: %d %d", in, out)
	}
	if got := cpuPctBetween(cpuSample{total: 100, idle: 90}, cpuSample{total: 200, idle: 250}); got != 0 {
		t.Fatalf("idle>total cpu%% = %v, want 0", got)
	}
}
