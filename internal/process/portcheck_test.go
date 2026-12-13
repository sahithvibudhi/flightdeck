package process

import (
	"net"
	"os"
	"testing"
	"time"
)

// The test process opens a real listener and the /proc plumbing must
// find it: inode table, fd scan, and port extraction all exercised
// against the live kernel rather than fixtures.
func TestListeningPortsFindsOwnListener(t *testing.T) {
	if _, err := os.Stat("/proc/net/tcp"); err != nil {
		t.Skip("no /proc/net/tcp on this platform")
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()
	want := ln.Addr().(*net.TCPAddr).Port

	inodes := listenInodes()
	if inodes == nil {
		t.Fatal("listenInodes returned nil on Linux")
	}

	ports := listeningPorts([]int{os.Getpid()}, inodes)
	for _, p := range ports {
		if p == want {
			return
		}
	}
	t.Fatalf("port %d not found in %v", want, ports)
}

// End to end through a Snapshot: the test process stands in for an app,
// so ps, the pid fallback, and the socket scan all run for real.
func TestSnapshotPortCheckAndMetrics(t *testing.T) {
	if _, err := os.Stat("/proc/net/tcp"); err != nil {
		t.Skip("no /proc/net/tcp on this platform")
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()
	port := ln.Addr().(*net.TCPAddr).Port

	m := &Manager{procs: map[string]*proc{
		"app":     {pid: os.Getpid(), startedAt: time.Now().Add(-time.Minute)},
		"booting": {pid: os.Getpid(), startedAt: time.Now()},
	}}
	snap := m.Snapshot()

	if got, _ := snap.PortCheck("app", port); got != "ok" {
		t.Errorf("PortCheck on the bound port = %q, want ok", got)
	}
	got, ports := snap.PortCheck("app", 1)
	if got != "mismatch" || len(ports) == 0 {
		t.Errorf("PortCheck on an unbound port = %q %v, want mismatch with ports", got, ports)
	}
	if got, _ := snap.PortCheck("booting", 1); got != "" {
		t.Errorf("PortCheck inside the grace period = %q, want empty", got)
	}
	if got, _ := snap.PortCheck("missing", port); got != "" {
		t.Errorf("PortCheck for a stopped app = %q, want empty", got)
	}
	if mt := snap.AppMetrics("app"); mt.Memory <= 0 {
		t.Errorf("AppMetrics memory = %v, want > 0", mt.Memory)
	}
}
