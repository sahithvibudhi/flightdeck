package api

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"path/filepath"

	"github.com/sahithvibudhi/flightdeck/internal/auth"
	"github.com/sahithvibudhi/flightdeck/internal/db"
	"github.com/sahithvibudhi/flightdeck/internal/setup"
)

type SetupHandler struct {
	database *sql.DB
	dataDir  string
	// Wrong setup codes count against the same per-IP budget as failed
	// logins, so the code can't be brute forced.
	limiter *loginLimiter
}

func NewSetupHandler(database *sql.DB, dataDir string) *SetupHandler {
	return &SetupHandler{database: database, dataDir: dataDir, limiter: newLoginLimiter()}
}

func (h *SetupHandler) Status(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]bool{"needs_setup": setup.NeedsSetup(h.database)})
}

type completeSetupRequest struct {
	Username  string `json:"username"`
	Password  string `json:"password"`
	Domain    string `json:"domain"`
	SetupCode string `json:"setup_code"`
}

/*
Complete creates the admin account on first run. It is only valid while
no config exists — once setup is done the endpoint permanently returns 409,
so it cannot be used to reset credentials. It also requires the one-time
setup code printed by the installer, so a stranger who finds a fresh
server's IP first can't claim it.
*/
func (h *SetupHandler) Complete(w http.ResponseWriter, r *http.Request) {
	if !setup.NeedsSetup(h.database) {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "setup is already complete"})
		return
	}

	var req completeSetupRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
		return
	}

	ip := clientIP(r)
	if !h.limiter.allow(ip) {
		writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": "too many attempts, try again later"})
		return
	}
	if !setup.CheckSetupCode(h.dataDir, req.SetupCode) {
		h.limiter.recordFailure(ip)
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "wrong setup code. Find it with: sudo cat " + filepath.Join(h.dataDir, "setup-code")})
		return
	}

	if err := setup.CreateConfig(h.database, req.Username, req.Password, req.Domain); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}

	cfg, err := db.GetConfig(h.database)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "setup saved but failed to load config"})
		return
	}

	token, err := auth.IssueToken(cfg.AdminUsername, cfg.JWTSecret)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "setup saved but failed to issue token"})
		return
	}

	setup.ClearSetupCode(h.dataDir)
	writeJSON(w, http.StatusCreated, map[string]string{"token": token})
}
