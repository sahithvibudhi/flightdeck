package process

import (
	"os"
	"strconv"
	"strings"
	"time"
)

// clockTicks is USER_HZ, which Linux fixes at 100 for user space.
const clockTicks = 100

// cpuReading is an app's total CPU time at one moment.
type cpuReading struct {
	pid   int
	ticks uint64
	at    time.Time
}

/*
Sample measures every running app since the previous call. ps only
reports the average over a process's whole life, which hides a busy
minute in an app that has been up for days, so this compares two reads of
CPU time instead. The result is also what AppMetrics reports until the
next call. On systems without /proc it falls back to ps.
*/
func (m *Manager) Sample() map[string]Metrics {
	snap := m.Snapshot()
	m.mu.Lock()
	pids := make(map[string]int, len(m.procs))
	for id, p := range m.procs {
		pids[id] = p.pid
	}
	m.mu.Unlock()

	now := time.Now()
	readings := make(map[string]cpuReading, len(pids))
	recent := make(map[string]float64, len(pids))
	for id, pid := range pids {
		g := snap.table().lookup(pid)
		if g == nil {
			continue
		}
		ticks, ok := groupTicks(g.pids)
		if !ok {
			continue
		}
		cur := cpuReading{pid: pid, ticks: ticks, at: now}
		readings[id] = cur
		if prev, seen := m.cpuPrev[id]; seen && prev.pid == pid {
			recent[id] = cpuBetween(prev, cur)
		}
	}

	m.mu.Lock()
	m.cpuPrev, m.cpuRecent = readings, recent
	m.mu.Unlock()

	out := make(map[string]Metrics, len(pids))
	for id := range pids {
		out[id] = snap.AppMetrics(id)
	}
	return out
}

// cpuBetween is the percentage of one core used between two readings.
// Ticks can go down when a child exits before its parent collects it.
func cpuBetween(prev, cur cpuReading) float64 {
	secs := cur.at.Sub(prev.at).Seconds()
	if secs <= 0 || cur.ticks <= prev.ticks {
		return 0
	}
	return float64(cur.ticks-prev.ticks) / clockTicks / secs * 100
}

func groupTicks(pids []int) (uint64, bool) {
	var total uint64
	found := false
	for _, pid := range pids {
		data, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
		if err != nil {
			continue
		}
		if t, ok := parseStatTicks(string(data)); ok {
			total += t
			found = true
		}
	}
	return total, found
}

// parseStatTicks adds up utime, stime, and the same for children already
// collected (cutime, cstime) from /proc/<pid>/stat. The command name can
// contain spaces and parentheses, so fields are counted after the last ")".
func parseStatTicks(stat string) (uint64, bool) {
	i := strings.LastIndexByte(stat, ')')
	if i < 0 {
		return 0, false
	}
	f := strings.Fields(stat[i+1:])
	if len(f) < 15 {
		return 0, false
	}
	var total uint64
	for _, s := range f[11:15] {
		n, err := strconv.ParseUint(s, 10, 64)
		if err != nil {
			return 0, false
		}
		total += n
	}
	return total, true
}
