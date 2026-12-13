package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sahithvibudhi/flightdeck/internal/setup"
	"github.com/sahithvibudhi/flightdeck/internal/testutil"
)

// newSetup returns a handler over a fresh data dir plus its setup code.
func newSetup(t *testing.T) (*SetupHandler, string, string) {
	t.Helper()
	dir := t.TempDir()
	code, err := setup.EnsureSetupCode(dir)
	if err != nil {
		t.Fatal(err)
	}
	return NewSetupHandler(testutil.NewTestDB(t), dir), code, dir
}

func postSetup(h *SetupHandler, fields map[string]string) *httptest.ResponseRecorder {
	body, _ := json.Marshal(fields)
	rr := httptest.NewRecorder()
	h.Complete(rr, httptest.NewRequest("POST", "/api/setup", bytes.NewReader(body)))
	return rr
}

func TestSetupStatus_NeedsSetup(t *testing.T) {
	h, _, _ := newSetup(t)

	rr := httptest.NewRecorder()
	h.Status(rr, httptest.NewRequest("GET", "/api/setup/status", nil))

	var resp map[string]bool
	json.Unmarshal(rr.Body.Bytes(), &resp)
	if !resp["needs_setup"] {
		t.Error("expected needs_setup=true on fresh database")
	}
}

func TestSetupComplete_CreatesAdminAndIssuesToken(t *testing.T) {
	h, code, dir := newSetup(t)

	rr := postSetup(h, map[string]string{"username": "admin", "password": "supersecret", "setup_code": code})

	if rr.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", rr.Code, rr.Body.String())
	}
	var resp map[string]string
	json.Unmarshal(rr.Body.Bytes(), &resp)
	if resp["token"] == "" {
		t.Error("expected a token in the response")
	}

	rr = httptest.NewRecorder()
	h.Status(rr, httptest.NewRequest("GET", "/api/setup/status", nil))
	var status map[string]bool
	json.Unmarshal(rr.Body.Bytes(), &status)
	if status["needs_setup"] {
		t.Error("expected needs_setup=false after setup")
	}
	if _, err := os.Stat(filepath.Join(dir, "setup-code")); !os.IsNotExist(err) {
		t.Error("expected the setup code file to be removed after setup")
	}
}

func TestSetupComplete_RejectsWhenAlreadyConfigured(t *testing.T) {
	db := testutil.NewTestDB(t)
	testutil.SeedConfig(t, db)
	h := NewSetupHandler(db, t.TempDir())

	rr := postSetup(h, map[string]string{"username": "evil", "password": "hackerman1"})

	if rr.Code != http.StatusConflict {
		t.Fatalf("expected 409, got %d", rr.Code)
	}
}

func TestSetupComplete_RejectsShortPassword(t *testing.T) {
	h, code, _ := newSetup(t)

	rr := postSetup(h, map[string]string{"username": "admin", "password": "short", "setup_code": code})

	if rr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rr.Code)
	}
}

func TestSetupComplete_RequiresSetupCode(t *testing.T) {
	h, code, _ := newSetup(t)

	for _, bad := range []string{"", "AAAA-AAAA", code + "X"} {
		rr := postSetup(h, map[string]string{"username": "evil", "password": "hackerman1", "setup_code": bad})
		if rr.Code != http.StatusForbidden {
			t.Fatalf("code %q: expected 403, got %d", bad, rr.Code)
		}
	}

	rr := httptest.NewRecorder()
	h.Status(rr, httptest.NewRequest("GET", "/api/setup/status", nil))
	var status map[string]bool
	json.Unmarshal(rr.Body.Bytes(), &status)
	if !status["needs_setup"] {
		t.Fatal("a rejected code must not create the admin")
	}
}

func TestSetupComplete_CodeIgnoresCaseAndDash(t *testing.T) {
	h, code, _ := newSetup(t)
	loose := " " + strings.ToLower(strings.ReplaceAll(code, "-", "")) + " "

	rr := postSetup(h, map[string]string{"username": "admin", "password": "supersecret", "setup_code": loose})
	if rr.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", rr.Code, rr.Body.String())
	}
}

func TestSetupComplete_RateLimitsWrongCodes(t *testing.T) {
	h, code, _ := newSetup(t)

	for i := 0; i < loginMaxFailures; i++ {
		postSetup(h, map[string]string{"username": "evil", "password": "hackerman1", "setup_code": "WRONG"})
	}
	// Even the right code is refused once the IP is locked out.
	rr := postSetup(h, map[string]string{"username": "admin", "password": "supersecret", "setup_code": code})
	if rr.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 after repeated wrong codes, got %d", rr.Code)
	}
}

func TestSetupComplete_MissingCodeFileFailsClosed(t *testing.T) {
	h := NewSetupHandler(testutil.NewTestDB(t), t.TempDir())
	rr := postSetup(h, map[string]string{"username": "admin", "password": "supersecret", "setup_code": ""})
	if rr.Code != http.StatusForbidden {
		t.Fatalf("expected 403 with no code file, got %d", rr.Code)
	}
}
