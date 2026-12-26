package process

import (
	"fmt"
	"os/exec"
	"strconv"
	"strings"
)

type Metrics struct {
	CPU    float64 `json:"cpu_percent"`
	Memory float64 `json:"memory_mb"`
}

// groupStat is one process group's totals from a ps read.
type groupStat struct {
	cpu   float64
	rssKB float64
	pids  []int
}

// psTable is a parsed `ps -eo pid=,pgid=,pcpu=,rss=`, indexed by group
// and by pid.
type psTable struct {
	groups map[int]*groupStat
	pids   map[int]*groupStat // single-process stats, for non-leaders
}

/*
parsePS indexes ps output by process group. Start commands run via sh -c
with Setpgid, so the leader pid is the group id; summing over the group
counts the app and its children instead of just the shell. Malformed
lines are skipped.
*/
func parsePS(out string) psTable {
	t := psTable{groups: make(map[int]*groupStat), pids: make(map[int]*groupStat)}
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 4 {
			continue
		}
		pid, err1 := strconv.Atoi(fields[0])
		pgid, err2 := strconv.Atoi(fields[1])
		cpu, err3 := strconv.ParseFloat(fields[2], 64)
		rss, err4 := strconv.ParseFloat(fields[3], 64)
		if err1 != nil || err2 != nil || err3 != nil || err4 != nil {
			continue
		}

		g := t.groups[pgid]
		if g == nil {
			g = &groupStat{}
			t.groups[pgid] = g
		}
		g.cpu += cpu
		g.rssKB += rss
		g.pids = append(g.pids, pid)

		t.pids[pid] = &groupStat{cpu: cpu, rssKB: rss, pids: []int{pid}}
	}
	return t
}

// lookup returns the group led by pid, falling back to the single
// process when pid is not a group leader.
func (t psTable) lookup(pid int) *groupStat {
	if g := t.groups[pid]; g != nil {
		return g
	}
	return t.pids[pid]
}

/*
Snapshot is one read of the process table shared by every app in a
request. The dashboard polls the app list every few seconds; reading
ps and the socket table once per request instead of once per app keeps
that poll flat as the app count grows. Both reads are lazy, so a list
with nothing running costs nothing.
*/
type Snapshot struct {
	m *Manager

	ps         *psTable
	inodes     map[uint64]int // nil when /proc/net is unavailable
	inodesRead bool
}

func (m *Manager) Snapshot() *Snapshot {
	return &Snapshot{m: m}
}

func (s *Snapshot) table() psTable {
	if s.ps == nil {
		t := psTable{}
		if out, err := exec.Command("ps", "-eo", "pid=,pgid=,pcpu=,rss=").Output(); err == nil {
			t = parsePS(string(out))
		}
		s.ps = &t
	}
	return *s.ps
}

func (s *Snapshot) proc(appID string) *proc {
	s.m.mu.Lock()
	defer s.m.mu.Unlock()
	p, running := s.m.procs[appID]
	if !running || p.pid <= 0 {
		return nil
	}
	return p
}

// AppMetrics returns recent CPU (see Manager.Sample) and memory for the app's process group, or
// zeroes when it is not running or can't be read.
func (s *Snapshot) AppMetrics(appID string) Metrics {
	p := s.proc(appID)
	if p == nil {
		return Metrics{}
	}
	g := s.table().lookup(p.pid)
	if g == nil {
		return Metrics{}
	}
	cpu := g.cpu
	s.m.mu.Lock()
	if recent, ok := s.m.cpuRecent[appID]; ok && s.m.cpuPrev[appID].pid == p.pid {
		cpu = recent
	}
	s.m.mu.Unlock()
	return Metrics{
		CPU:    roundTo(cpu, 1),
		Memory: roundTo(g.rssKB/1024, 1),
	}
}

func roundTo(val float64, places int) float64 {
	rounded, _ := strconv.ParseFloat(fmt.Sprintf("%.*f", places, val), 64)
	return rounded
}
