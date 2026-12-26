package api

import (
	"archive/zip"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"github.com/go-chi/chi/v5"
	"github.com/sahithvibudhi/flightdeck/internal/auth"
	"github.com/sahithvibudhi/flightdeck/internal/db"
	"github.com/sahithvibudhi/flightdeck/internal/git"
	"github.com/sahithvibudhi/flightdeck/internal/process"
	"github.com/sahithvibudhi/flightdeck/internal/system"
)

var appNameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)

type AppsHandler struct {
	database *sql.DB
	pm       *process.Manager
	dataDir  string

	// Deploys are serialized per app: concurrent triggers (rapid webhook
	// pushes) coalesce into one pending re-run instead of racing pulls
	// and builds in the same directory.
	createMu      sync.Mutex
	deployMu      sync.Mutex
	deploying     map[string]bool
	pendingDeploy map[string]string

	// Live deploy output, keyed by deployment id (see deploy_logs.go).
	deployLogs *deployLogHub
}

func NewAppsHandler(database *sql.DB, pm *process.Manager, dataDir string) *AppsHandler {
	return &AppsHandler{
		database:      database,
		pm:            pm,
		dataDir:       dataDir,
		deploying:     make(map[string]bool),
		pendingDeploy: make(map[string]string),
		deployLogs:    newDeployLogHub(),
	}
}

type createAppRequest struct {
	Name       string `json:"name"`
	StartCmd   string `json:"start_command"`
	BuildCmd   string `json:"build_command"`
	Port       int    `json:"port"`
	RepoURL    string `json:"repo_url"`
	Branch     string `json:"branch"`
	WorkDir    string `json:"work_dir"`
	HealthPath string `json:"health_path"`
}

// Optional fields are pointers so a partial update can't wipe them:
// absent means keep the current value, empty string means clear it.
type updateAppRequest struct {
	Name       string  `json:"name"`
	StartCmd   string  `json:"start_command"`
	BuildCmd   *string `json:"build_command"`
	Port       int     `json:"port"`
	RepoURL    *string `json:"repo_url"`
	Branch     *string `json:"branch"`
	WorkDir    string  `json:"work_dir"`
	HealthPath *string `json:"health_path"`
}

type appResponse struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Port int    `json:"port"`
	// URLPort is the port the app is actually serving on right now.
	// After a zero-downtime deploy that can be the standby port rather
	// than the configured one, so links must use this field.
	URLPort       int      `json:"url_port"`
	StartCmd      string   `json:"start_command"`
	BuildCmd      string   `json:"build_command"`
	WorkDir       string   `json:"work_dir"`
	WebhookSecret string   `json:"webhook_secret"`
	HealthPath    string   `json:"health_path"`
	Status        string   `json:"status"`
	RepoURL       *string  `json:"repo_url"`
	Branch        *string  `json:"branch"`
	Domains       []string `json:"domains"`
	CPU           float64  `json:"cpu_percent"`
	Memory        float64  `json:"memory_mb"`
	CreatedAt     string   `json:"created_at"`
	// Latest deployment, if any, so lists can show recency at a glance.
	LastDeployAt     string `json:"last_deploy_at,omitempty"`
	LastDeployStatus string `json:"last_deploy_status,omitempty"`
	LastDeployMsg    string `json:"last_deploy_msg,omitempty"`

	lastDeployRunning bool
	lastDeployDetail  string
	// PortCheck says whether the running process group actually listens
	// on url_port: "ok", "mismatch" (with the ports it does listen on),
	// or absent when unknown (stopped, just started, or not Linux).
	PortCheck      string `json:"port_check,omitempty"`
	ListeningPorts []int  `json:"listening_ports,omitempty"`
}

func (h *AppsHandler) buildAppResponse(a *db.App) appResponse {
	return h.buildAppResponseWith(a, h.pm.Snapshot())
}

// buildAppResponseWith takes a shared process snapshot so list requests
// read the process table once rather than once per app.
func (h *AppsHandler) buildAppResponseWith(a *db.App, snap *process.Snapshot) appResponse {
	domains, _ := db.ListDomains(h.database, a.ID)
	var domainNames []string
	for _, d := range domains {
		domainNames = append(domainNames, d.Domain)
	}
	if domainNames == nil {
		domainNames = []string{}
	}

	metrics := snap.AppMetrics(a.ID)

	resp := appResponse{
		ID:            a.ID,
		Name:          a.Name,
		Port:          a.Port,
		URLPort:       a.EffectivePort(),
		StartCmd:      a.StartCmd,
		BuildCmd:      a.BuildCmd,
		WorkDir:       a.WorkDir,
		WebhookSecret: a.WebhookSecret,
		HealthPath:    a.HealthPath,
		Status:        a.Status,
		Domains:       domainNames,
		CPU:           metrics.CPU,
		Memory:        metrics.Memory,
		CreatedAt:     a.CreatedAt,
	}
	if a.RepoURL.Valid {
		resp.RepoURL = &a.RepoURL.String
	}
	if a.Branch.Valid {
		resp.Branch = &a.Branch.String
	}
	if dep, err := db.LatestDeployment(h.database, a.ID); err == nil && dep != nil {
		resp.LastDeployAt = dep.StartedAt
		resp.LastDeployStatus = dep.Status
		resp.LastDeployMsg = dep.CommitMsg
		resp.lastDeployDetail = dep.Detail
		resp.lastDeployRunning = dep.ID == a.RunningDeployment
	}
	if a.Status == "running" {
		resp.PortCheck, resp.ListeningPorts = snap.PortCheck(a.ID, a.EffectivePort())
	}
	return resp
}

func (h *AppsHandler) List(w http.ResponseWriter, r *http.Request) {
	apps, err := db.ListApps(h.database)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to list apps"})
		return
	}

	resp := make([]appResponse, 0, len(apps))
	snap := h.pm.Snapshot()
	for _, a := range apps {
		ar := h.buildAppResponseWith(&a, snap)
		// Webhook secrets grant deploy access, so a read-scoped token
		// must not see them.
		if isTokenAuth(r) {
			ar.WebhookSecret = ""
		}
		resp = append(resp, ar)
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *AppsHandler) Create(w http.ResponseWriter, r *http.Request) {
	var req createAppRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
		return
	}

	if req.Name == "" || req.StartCmd == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "name and start_command are required"})
		return
	}

	if !appNameRe.MatchString(req.Name) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "name must be lowercase letters, digits, and hyphens (max 63 chars)"})
		return
	}

	if req.WorkDir != "" && req.RepoURL != "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "work_dir and repo_url are mutually exclusive"})
		return
	}

	appDir := filepath.Join(h.dataDir, "apps", req.Name)
	logPath := filepath.Join(appDir, "app.log")

	if req.WorkDir != "" {
		if err := checkWorkDir(req.WorkDir); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		// Apps running from an existing server path keep their logs under
		// the data dir so we never write into the user's directory tree.
		logPath = filepath.Join(h.dataDir, "logs", req.Name+".log")
		if err := os.MkdirAll(filepath.Join(h.dataDir, "logs"), 0755); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to create log directory"})
			return
		}
	}

	var repoURL, branch sql.NullString
	if req.RepoURL != "" {
		if taken, _ := db.AppNameTaken(h.database, req.Name); taken {
			writeJSON(w, http.StatusConflict, map[string]string{"error": "an app with this name already exists"})
			return
		}
		if err := git.Clone(req.RepoURL, appDir, req.Branch, h.gitToken()); err != nil {
			writeCloneError(w, err)
			return
		}
		if req.Branch == "" {
			// Remember the repository's default branch.
			if req.Branch, _ = git.CurrentBranch(appDir); req.Branch == "" {
				req.Branch = "main"
			}
		}
		repoURL = sql.NullString{String: req.RepoURL, Valid: true}
		branch = sql.NullString{String: req.Branch, Valid: true}
	}

	app, err := h.insertApp(req.Name, req.StartCmd, req.BuildCmd, req.WorkDir, req.Port, logPath, repoURL, branch)
	if err != nil {
		if repoURL.Valid {
			os.RemoveAll(appDir) // cloned just above; leaving it would block a retry
		}
		writeJSON(w, http.StatusConflict, map[string]string{"error": "app name already exists or port conflict"})
		return
	}

	// Every app gets a webhook secret so push-to-deploy works out of the box.
	if secret, err := auth.GenerateSecret(); err == nil {
		if err := db.SetWebhookSecret(h.database, app.ID, secret); err == nil {
			app.WebhookSecret = secret
		}
	}

	if req.HealthPath != "" {
		if err := db.SetHealthPath(h.database, app.ID, req.HealthPath); err == nil {
			app.HealthPath = req.HealthPath
		}
	}

	syncRoutes(app)
	writeJSON(w, http.StatusCreated, h.buildAppResponse(app))
}

// insertApp stores a new app. Port 0 picks a free one; the lock keeps two
// simultaneous creates from picking the same.
func (h *AppsHandler) insertApp(name, startCmd, buildCmd, workDir string, port int, logPath string, repoURL, branch sql.NullString) (*db.App, error) {
	h.createMu.Lock()
	defer h.createMu.Unlock()
	if port <= 0 {
		var err error
		if port, err = db.NextPort(h.database); err != nil {
			return nil, err
		}
		for system.PortInUse(port) {
			if port++; port > 65535 {
				return nil, errors.New("no free port")
			}
		}
	}
	return db.InsertApp(h.database, name, startCmd, buildCmd, workDir, port, logPath, repoURL, branch)
}

func checkWorkDir(dir string) error {
	if !filepath.IsAbs(dir) {
		return fmt.Errorf("work_dir must be an absolute path")
	}
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return fmt.Errorf("work_dir does not exist or is not a directory")
	}
	return nil
}

func (h *AppsHandler) gitToken() string {
	cfg, err := db.GetConfig(h.database)
	if err != nil || !cfg.GitToken.Valid {
		return ""
	}
	return cfg.GitToken.String
}

func (h *AppsHandler) appDir(app *db.App) string {
	if app.WorkDir != "" {
		return app.WorkDir
	}
	return filepath.Join(h.dataDir, "apps", app.Name)
}

func (h *AppsHandler) Get(w http.ResponseWriter, r *http.Request) {
	app, err := db.GetApp(h.database, chi.URLParam(r, "id"))
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "app not found"})
		return
	}
	resp := h.buildAppResponse(app)
	if isTokenAuth(r) {
		resp.WebhookSecret = ""
	}
	writeJSON(w, http.StatusOK, resp)
}

/*
RotateWebhookSecret replaces the app's push-to-deploy secret. The old
webhook URL stops working immediately; the response carries the new
secret exactly once-style like token creation.
*/
func (h *AppsHandler) RotateWebhookSecret(w http.ResponseWriter, r *http.Request) {
	app, err := db.GetApp(h.database, chi.URLParam(r, "id"))
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "app not found"})
		return
	}

	secret, err := auth.GenerateSecret()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to generate secret"})
		return
	}
	if err := db.SetWebhookSecret(h.database, app.ID, secret); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to save secret"})
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{"webhook_secret": secret})
}

func (h *AppsHandler) Delete(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	app, err := db.GetApp(h.database, id)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "app not found"})
		return
	}

	h.pm.StopApp(id)

	domains, _ := db.ListDomains(h.database, id)
	for _, d := range domains {
		_ = removeRoute(d.ID)
	}
	removeAppRoute(id)

	if err := db.DeleteApp(h.database, id); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to delete app"})
		return
	}

	// Clean up the managed app directory and log. A work_dir belongs to
	// the user and is never touched.
	if app.WorkDir == "" {
		os.RemoveAll(filepath.Join(h.dataDir, "apps", app.Name))
	} else {
		os.Remove(app.LogPath)
	}

	writeJSON(w, http.StatusOK, map[string]string{"message": "app deleted"})
}

func (h *AppsHandler) Start(w http.ResponseWriter, r *http.Request) {
	app, err := db.GetApp(h.database, chi.URLParam(r, "id"))
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "app not found"})
		return
	}

	if err := h.pm.StartApp(app); err != nil {
		writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{"message": "app started"})
}

func (h *AppsHandler) Stop(w http.ResponseWriter, r *http.Request) {
	if err := h.pm.StopApp(chi.URLParam(r, "id")); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": "app stopped"})
}

func (h *AppsHandler) Restart(w http.ResponseWriter, r *http.Request) {
	app, err := db.GetApp(h.database, chi.URLParam(r, "id"))
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "app not found"})
		return
	}

	if err := h.pm.RestartApp(app); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{"message": "app restarted"})
}

func (h *AppsHandler) Pull(w http.ResponseWriter, r *http.Request) {
	app, err := db.GetApp(h.database, chi.URLParam(r, "id"))
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "app not found"})
		return
	}

	if !app.RepoURL.Valid {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "app is not linked to a git repository"})
		return
	}

	output, err := git.Update(h.appDir(app), app.RepoURL.String, app.Branch.String, h.gitToken())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{"output": output})
}

func (h *AppsHandler) Logs(w http.ResponseWriter, r *http.Request) {
	app, err := db.GetApp(h.database, chi.URLParam(r, "id"))
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "app not found"})
		return
	}

	lines := 100
	if q := r.URL.Query().Get("lines"); q != "" {
		if n, err := strconv.Atoi(q); err == nil && n > 0 {
			lines = n
		}
	}

	logLines, err := process.TailLog(app.LogPath, lines)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to read logs"})
		return
	}

	if logLines == nil {
		logLines = []string{}
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{"lines": logLines})
}

func (h *AppsHandler) Update(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	existing, err := db.GetApp(h.database, id)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "app not found"})
		return
	}

	var req updateAppRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
		return
	}

	if req.Name == "" {
		req.Name = existing.Name
	}
	if req.StartCmd == "" {
		req.StartCmd = existing.StartCmd
	}
	if req.Port <= 0 {
		req.Port = existing.Port
	}
	if req.WorkDir == "" {
		req.WorkDir = existing.WorkDir
	}

	if !appNameRe.MatchString(req.Name) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "name must be lowercase letters, digits, and hyphens (max 63 chars)"})
		return
	}

	renamed := req.Name != existing.Name
	if renamed && h.pm.IsRunning(id) {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "stop the app before renaming it"})
		return
	}

	logPath := existing.LogPath
	if renamed && existing.WorkDir == "" {
		oldDir := filepath.Join(h.dataDir, "apps", existing.Name)
		newDir := filepath.Join(h.dataDir, "apps", req.Name)
		if _, err := os.Stat(oldDir); err == nil {
			if err := os.Rename(oldDir, newDir); err != nil {
				writeJSON(w, http.StatusConflict, map[string]string{"error": "failed to move app directory: " + err.Error()})
				return
			}
		}
		logPath = filepath.Join(newDir, "app.log")
	}

	buildCmd := existing.BuildCmd
	if req.BuildCmd != nil {
		buildCmd = *req.BuildCmd
	}

	repoURL := existing.RepoURL
	branch := existing.Branch
	if req.RepoURL != nil {
		if *req.RepoURL == "" {
			repoURL = sql.NullString{}
			branch = sql.NullString{}
		} else {
			repoURL = sql.NullString{String: *req.RepoURL, Valid: true}
			b := "main"
			if req.Branch != nil && *req.Branch != "" {
				b = *req.Branch
			} else if existing.Branch.Valid {
				b = existing.Branch.String
			}
			branch = sql.NullString{String: b, Valid: true}
		}
	} else if req.Branch != nil && *req.Branch != "" && existing.RepoURL.Valid {
		branch = sql.NullString{String: *req.Branch, Valid: true}
	}

	if err := db.UpdateApp(h.database, id, req.Name, req.StartCmd, buildCmd, req.WorkDir, req.Port, logPath, repoURL, branch); err != nil {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "update failed: " + err.Error()})
		return
	}

	if req.HealthPath != nil {
		if err := db.SetHealthPath(h.database, id, *req.HealthPath); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to save health path"})
			return
		}
	}

	app, _ := db.GetApp(h.database, id)
	if app == nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to reload app"})
		return
	}

	// Config edits must take effect immediately: domains re-point at the
	// new port, and a running process is restarted with the new command,
	// port, and directory. Previously edits were silently inert until a
	// manual stop/start, and port changes broke existing domains.
	if app.Port != existing.Port {
		domains, _ := db.ListDomains(h.database, id)
		for _, d := range domains {
			_ = removeRoute(d.ID)
			if err := addRoute(d.ID, d.Domain, app.Port); err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "app updated but failed to re-route domain " + d.Domain})
				return
			}
		}
	}

	if renamed || app.Port != existing.Port {
		syncRoutes(app)
	}

	configChanged := app.Port != existing.Port || app.StartCmd != existing.StartCmd || app.WorkDir != existing.WorkDir
	if configChanged && h.pm.IsRunning(id) {
		if err := h.pm.RestartApp(app); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "app updated but restart failed: " + err.Error()})
			return
		}
	}

	writeJSON(w, http.StatusOK, h.buildAppResponse(app))
}

func (h *AppsHandler) Upload(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	app, err := db.GetApp(h.database, id)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "app not found"})
		return
	}

	if status, err := receiveZip(r, h.appDir(app)); err != nil {
		writeJSON(w, status, map[string]string{"error": err.Error()})
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{"message": "uploaded and extracted"})
}

// receiveZip extracts the zip in a multipart "file" field into dir. On
// failure it also returns the HTTP status that fits.
func receiveZip(r *http.Request, dir string) (int, error) {
	if err := r.ParseMultipartForm(64 << 20); err != nil {
		return http.StatusBadRequest, fmt.Errorf("invalid multipart form")
	}
	defer r.MultipartForm.RemoveAll()
	file, _, err := r.FormFile("file")
	if err != nil {
		return http.StatusBadRequest, fmt.Errorf("file field is required")
	}
	defer file.Close()

	tmpFile, err := os.CreateTemp("", "flightdeck-upload-*.zip")
	if err != nil {
		return http.StatusInternalServerError, fmt.Errorf("failed to create temp file")
	}
	defer os.Remove(tmpFile.Name())
	defer tmpFile.Close()
	if _, err := io.Copy(tmpFile, file); err != nil {
		return http.StatusInternalServerError, fmt.Errorf("failed to save upload")
	}

	if err := os.MkdirAll(dir, 0755); err != nil {
		return http.StatusInternalServerError, fmt.Errorf("failed to create app directory")
	}
	if err := extractZip(tmpFile.Name(), dir); err != nil {
		return http.StatusUnprocessableEntity, fmt.Errorf("failed to extract zip: %w", err)
	}
	return http.StatusOK, nil
}

func extractZip(src, dest string) error {
	r, err := zip.OpenReader(src)
	if err != nil {
		return err
	}
	defer r.Close()

	for _, f := range r.File {
		target := filepath.Join(dest, f.Name)
		// Zip-slip protection
		if !strings.HasPrefix(filepath.Clean(target), filepath.Clean(dest)+string(os.PathSeparator)) {
			return fmt.Errorf("illegal file path: %s", f.Name)
		}

		if f.FileInfo().IsDir() {
			os.MkdirAll(target, 0755)
			continue
		}

		if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
			return err
		}

		out, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, f.Mode())
		if err != nil {
			return err
		}

		rc, err := f.Open()
		if err != nil {
			out.Close()
			return err
		}

		_, err = io.Copy(out, rc)
		rc.Close()
		out.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

var removeRoute = func(id string) error { return nil }

func SetRouteRemover(fn func(string) error) {
	removeRoute = fn
}

var addRoute = func(id, domain string, port int) error { return nil }

func SetRouteAdder(fn func(string, string, int) error) {
	addRoute = fn
}

// syncRoutes and removeAppRoute maintain each app's built-in address.
// Best effort: when Caddy is down, routes are registered once it is back.
var syncRoutes = func(app *db.App) {}
var removeAppRoute = func(appID string) {}
