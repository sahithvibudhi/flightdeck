package setup

import (
	"crypto/rand"
	"crypto/subtle"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/sahithvibudhi/flightdeck/internal/auth"
	"github.com/sahithvibudhi/flightdeck/internal/db"
)

/*
CreateConfig validates the admin credentials, generates a JWT secret,
and persists the initial config. It is shared by the terminal wizard,
the web setup endpoint, and env-based headless provisioning.
*/
func CreateConfig(database *sql.DB, username, password, domain string) error {
	username = strings.TrimSpace(username)
	if username == "" {
		return fmt.Errorf("username cannot be empty")
	}
	if len(password) < 8 {
		return fmt.Errorf("password must be at least 8 characters")
	}

	hash, err := auth.HashPassword(password)
	if err != nil {
		return err
	}

	secret, err := auth.GenerateSecret()
	if err != nil {
		return err
	}

	cfg := &db.Config{
		AdminUsername: username,
		AdminPassword: hash,
		JWTSecret:     secret,
	}
	if domain = strings.TrimSpace(domain); domain != "" {
		cfg.PanelDomain = sql.NullString{String: domain, Valid: true}
	}

	if err := db.InsertConfig(database, cfg); err != nil {
		return fmt.Errorf("save config: %w", err)
	}
	return nil
}

/*
SeedFromEnv creates the admin account from FLIGHTDECK_ADMIN_USER and
FLIGHTDECK_ADMIN_PASSWORD so automated provisioning (cloud-init, Ansible)
can skip interactive setup entirely. Returns true if config was created.
*/
func SeedFromEnv(database *sql.DB) (bool, error) {
	username := os.Getenv("FLIGHTDECK_ADMIN_USER")
	password := os.Getenv("FLIGHTDECK_ADMIN_PASSWORD")
	if username == "" || password == "" {
		return false, nil
	}
	if err := CreateConfig(database, username, password, os.Getenv("FLIGHTDECK_PANEL_DOMAIN")); err != nil {
		return false, fmt.Errorf("seed admin from environment: %w", err)
	}
	return true, nil
}

const setupCodeFile = "setup-code"

// Unambiguous alphabet: no 0/O, 1/I/L, so the code survives being read
// off a terminal and typed into a browser.
const setupCodeAlphabet = "ABCDEFGHJKMNPQRSTUVWXYZ23456789"

/*
EnsureSetupCode returns the one-time code that browser setup requires,
creating it on first call. Until setup completes, the panel on :3000 is
reachable by anyone who finds the IP, and whoever finishes setup first
can run commands on the server. The code proves the person in the
browser also has shell access: it is printed by the installer, logged
to the journal, and stored root-only in the data dir. The file persists
across restarts so a code already copied stays valid.
*/
func EnsureSetupCode(dataDir string) (string, error) {
	path := filepath.Join(dataDir, setupCodeFile)
	if b, err := os.ReadFile(path); err == nil {
		if code := strings.TrimSpace(string(b)); code != "" {
			return code, nil
		}
	}

	raw := make([]byte, 8)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	code := make([]byte, 0, 9)
	for i, b := range raw {
		if i == 4 {
			code = append(code, '-')
		}
		code = append(code, setupCodeAlphabet[int(b)%len(setupCodeAlphabet)])
	}

	if err := os.WriteFile(path, append(code, '\n'), 0600); err != nil {
		return "", err
	}
	return string(code), nil
}

/*
CheckSetupCode compares a submitted code against the stored one in
constant time. Case, spaces, and the dash are ignored. A missing code
file fails closed.
*/
func CheckSetupCode(dataDir, submitted string) bool {
	b, err := os.ReadFile(filepath.Join(dataDir, setupCodeFile))
	if err != nil {
		return false
	}
	want := normalizeCode(string(b))
	got := normalizeCode(submitted)
	if want == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(want), []byte(got)) == 1
}

// ClearSetupCode removes the code once setup is done; it is never
// needed again.
func ClearSetupCode(dataDir string) {
	os.Remove(filepath.Join(dataDir, setupCodeFile))
}

func normalizeCode(s string) string {
	s = strings.ToUpper(s)
	return strings.Map(func(r rune) rune {
		if r == '-' || r == ' ' || r == '\n' || r == '\t' || r == '\r' {
			return -1
		}
		return r
	}, s)
}
