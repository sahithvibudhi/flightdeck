package process

import (
	"testing"
	"time"
)

func TestParseStatTicks(t *testing.T) {
	stat := "42 (node (web) x) S 1 42 42 0 -1 4194560 100 0 0 0 150 50 7 3 20 0 11 0 100 0 0"
	got, ok := parseStatTicks(stat)
	if !ok || got != 210 {
		t.Errorf("got %d, %v; want 210, true", got, ok)
	}
	if _, ok := parseStatTicks("garbage"); ok {
		t.Error("garbage should not parse")
	}
}

func TestCPUBetween(t *testing.T) {
	at := time.Now()
	prev := cpuReading{pid: 1, ticks: 1000, at: at}
	if got := cpuBetween(prev, cpuReading{pid: 1, ticks: 2500, at: at.Add(30 * time.Second)}); got != 50 {
		t.Errorf("15 seconds of CPU in 30 seconds should be 50%%, got %v", got)
	}
	if got := cpuBetween(prev, cpuReading{pid: 1, ticks: 900, at: at.Add(30 * time.Second)}); got != 0 {
		t.Errorf("a drop in ticks should read as 0, got %v", got)
	}
}
