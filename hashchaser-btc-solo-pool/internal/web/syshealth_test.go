package web

import "testing"

func TestSystemHealthCollectorLinux(t *testing.T) {
	c := newSystemHealthCollector("/")
	snap := c.Snapshot()
	if !snap.Available {
		t.Fatal("expected system health snapshot to be available")
	}
	if snap.MemTotalBytes == 0 {
		t.Fatal("expected non-zero MemTotalBytes from /proc/meminfo")
	}
	if snap.DiskTotalBytes == 0 {
		t.Fatal("expected non-zero DiskTotalBytes from statfs")
	}
	if snap.HostUptimeSec <= 0 {
		t.Fatalf("expected positive host uptime, got %d", snap.HostUptimeSec)
	}
	if len(snap.History) == 0 {
		t.Fatal("expected at least 1 sparkline sample")
	}
}
