package api

import (
	"fmt"
	"net"
	"net/http"
	"strings"

	"github.com/sahithvibudhi/flightdeck/internal/db"
	"github.com/sahithvibudhi/flightdeck/internal/process"
	"github.com/sahithvibudhi/flightdeck/internal/system"
)

// Status answers "is everything OK?" in one read. The dashboard, the CLI,
// and agents all use it, so they never disagree about what a problem is.
type Status struct {
	Healthy  bool             `json:"healthy"`
	Problems []Problem        `json:"problems"`
	Apps     []AppStatus      `json:"apps"`
	Server   *system.Snapshot `json:"server,omitempty"`
	ServerIP string           `json:"server_ip"`
	Caddy    struct {
		Running bool `json:"running"`
	} `json:"caddy"`
	Version string `json:"version"`
}

type Problem struct {
	App     string `json:"app,omitempty"`
	Message string `json:"message"`
	// Down is true when visitors can't reach the app at all.
	Down bool `json:"down,omitempty"`
	// Reason is the app's own words for why it failed, from its log.
	Reason string `json:"reason,omitempty"`
	// MissingEnv is set when the reason is an environment variable the app
	// needs and doesn't have.
	MissingEnv string `json:"missing_env,omitempty"`
	// LastGood is a version that worked, to roll back to.
	LastGood *LastGood `json:"last_good,omitempty"`
}

type LastGood struct {
	ID        string `json:"id"`
	CommitSHA string `json:"commit_sha"`
	CommitMsg string `json:"commit_msg"`
}

type AppStatus struct {
	Name       string  `json:"name"`
	Status     string  `json:"status"`
	URL        string  `json:"url,omitempty"`
	CPU        float64 `json:"cpu_percent"`
	Memory     float64 `json:"memory_mb"`
	LastDeploy string  `json:"last_deploy_at,omitempty"`
}

func (h *AppsHandler) Status(w http.ResponseWriter, r *http.Request) {
	apps, err := db.ListApps(h.database)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to list apps"})
		return
	}

	st := Status{Problems: []Problem{}, Apps: []AppStatus{}, ServerIP: system.ServerIP(), Version: Version}
	st.Caddy.Running = system.CaddyRunning()
	problem := func(app, format string, args ...any) {
		st.Problems = append(st.Problems, Problem{App: app, Message: fmt.Sprintf(format, args...)})
	}

	if !st.Caddy.Running {
		problem("", "Caddy is not running, so domains and HTTPS are off")
	}
	if hist := system.GetHistory(h.database).Snapshots; len(hist) > 0 {
		s := hist[len(hist)-1]
		st.Server = &s
		if s.DiskTotalMB > 0 && s.DiskUsedMB/s.DiskTotalMB >= 0.9 {
			problem("", "The disk is %.0f%% full", 100*s.DiskUsedMB/s.DiskTotalMB)
		}
		if s.MemoryTotalMB > 0 && s.MemoryUsedMB/s.MemoryTotalMB >= 0.9 {
			problem("", "Memory is %.0f%% used", 100*s.MemoryUsedMB/s.MemoryTotalMB)
		}
	}

	snap := h.pm.Snapshot()
	for i := range apps {
		a := h.buildAppResponseWith(&apps[i], snap)
		st.Apps = append(st.Apps, AppStatus{
			Name: a.Name, Status: a.Status, URL: appURL(a, r.Host, st.ServerIP, st.Caddy.Running),
			CPU: a.CPU, Memory: a.Memory, LastDeploy: a.LastDeployAt,
		})
		switch {
		case a.Status == "crashed":
			problem(a.Name, "keeps crashing and is down")
			h.explainCrash(&st.Problems[len(st.Problems)-1], &apps[i])
		case a.Status == "restarting", h.pm.CrashLooping(a.ID):
			problem(a.Name, "crashed and is restarting")
			h.explainCrash(&st.Problems[len(st.Problems)-1], &apps[i])
		case a.LastDeployStatus == "failed" && a.Status == "running" && a.lastDeployRunning:
			// The deploy failed, but its code was fixed since and is what runs.
		case a.LastDeployStatus == "failed" && a.Status == "running":
			problem(a.Name, "is up, but its last deploy failed")
		case a.LastDeployStatus == "failed":
			problem(a.Name, "is down after a failed deploy")
			p := &st.Problems[len(st.Problems)-1]
			h.explainCrash(p, &apps[i])
			if !a.lastDeployRunning {
				// Its code never ran, so the app's log is about something older.
				p.Reason, p.MissingEnv = a.lastDeployDetail, process.MissingEnv(a.lastDeployDetail)
			}
		case a.PortCheck == "mismatch":
			problem(a.Name, "is running but nothing listens on its port %d", a.URLPort)
		}
	}
	st.Healthy = len(st.Problems) == 0
	writeJSON(w, http.StatusOK, st)
}

// explainCrash fills in why an app is down and what would fix it.
func (h *AppsHandler) explainCrash(p *Problem, app *db.App) {
	p.Down = true
	p.Reason = process.CrashReason(app.LogPath)
	if key := process.MissingEnv(p.Reason); key != "" {
		p.MissingEnv = key
		envs, _ := db.ListEnvs(h.database, app.ID)
		for _, e := range envs {
			if e.Key == key && e.Value != "" {
				p.MissingEnv = "" // it is set by now, or something else is wrong
			}
		}
	}
	if !app.RepoURL.Valid {
		return
	}
	if good, err := db.LastGoodDeployment(h.database, app.ID); err == nil && good != nil {
		p.LastGood = &LastGood{ID: good.ID, CommitSHA: good.CommitSHA, CommitMsg: good.CommitMsg}
	}
}

/*
appURL is where to open an app: its own domain, else the sslip.io address
(needs Caddy), else the bare port. The IP the caller used is preferred,
because behind NAT the server only knows its private one.
*/
func appURL(a appResponse, reqHost, serverIP string, caddy bool) string {
	if len(a.Domains) > 0 {
		return "https://" + a.Domains[0]
	}
	host := serverIP
	if h, _, err := net.SplitHostPort(reqHost); err == nil {
		reqHost = h
	}
	if ip := net.ParseIP(reqHost); ip != nil && ip.To4() != nil && !ip.IsLoopback() {
		host = reqHost
	}
	if host == "" {
		return ""
	}
	if caddy && net.ParseIP(host).To4() != nil {
		return fmt.Sprintf("http://%s.%s.sslip.io", a.Name, strings.ReplaceAll(host, ".", "-"))
	}
	return "http://" + net.JoinHostPort(host, fmt.Sprint(a.URLPort))
}
