package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	dbpkg "github.com/sahithvibudhi/flightdeck/internal/db"
	"github.com/sahithvibudhi/flightdeck/internal/system"
)

func deployed(t *testing.T, h *AppsHandler, appID, status, sha, msg string) {
	t.Helper()
	id, err := dbpkg.InsertDeployment(h.database, appID, "token:claude")
	if err != nil {
		t.Fatal(err)
	}
	dbpkg.SetDeploymentCommit(h.database, id, sha, msg)
	dbpkg.FinishDeployment(h.database, id, status, "")
	// started_at has one-second precision; spread the rows out.
	h.database.Exec(`UPDATE deployments SET started_at = datetime(started_at, '-1 minute') WHERE id != ?`, id)
}

func TestStatusExplainsACrash(t *testing.T) {
	h, db := setupAppsHandler(t)
	if err := system.InitMetricsTable(db); err != nil {
		t.Fatal(err)
	}
	app := seedTestApp(t, db, "shop", 4000)
	logPath := filepath.Join(t.TempDir(), "app.log")
	os.WriteFile(logPath, []byte("Error: STRIPE_KEY is not set\n    at boot\n"), 0644)
	db.Exec(`UPDATE apps SET status = 'crashed', log_path = ?, repo_url = 'https://x/y' WHERE id = ?`, logPath, app.ID)
	deployed(t, h, app.ID, "success", "aaa", "Update cart")
	deployed(t, h, app.ID, "success", "bbb", "Fix quote")

	get := func() Problem {
		rr := httptest.NewRecorder()
		h.Status(rr, httptest.NewRequest("GET", "/api/status", nil))
		var st Status
		json.Unmarshal(rr.Body.Bytes(), &st)
		for _, p := range st.Problems {
			if p.App == "shop" {
				return p
			}
		}
		t.Fatalf("no problem reported: %s", rr.Body)
		return Problem{}
	}

	p := get()
	if !p.Down || p.Reason != "Error: STRIPE_KEY is not set" || p.MissingEnv != "STRIPE_KEY" {
		t.Errorf("unexpected problem: %+v", p)
	}
	if p.LastGood == nil || p.LastGood.CommitMsg != "Update cart" {
		t.Errorf("expected Update cart as the version to go back to, got %+v", p.LastGood)
	}

	if err := dbpkg.ReplaceEnvs(db, app.ID, []dbpkg.Env{{Key: "STRIPE_KEY", Value: "sk"}}); err != nil {
		t.Fatal(err)
	}
	if p := get(); p.MissingEnv != "" {
		t.Errorf("a variable that is set should not be asked for again: %+v", p)
	}
}

func TestRecentDeployments(t *testing.T) {
	h, db := setupAppsHandler(t)
	a, b := seedTestApp(t, db, "one", 4000), seedTestApp(t, db, "two", 4001)
	deployed(t, h, a.ID, "success", "aaa", "First")
	deployed(t, h, b.ID, "failed", "bbb", "Second")

	rr := httptest.NewRecorder()
	h.RecentDeployments(rr, httptest.NewRequest("GET", "/api/deployments", nil))
	var got []struct {
		AppName     string `json:"app_name"`
		CommitMsg   string `json:"commit_msg"`
		TriggeredBy string `json:"triggered_by"`
	}
	json.Unmarshal(rr.Body.Bytes(), &got)
	if len(got) != 2 || got[0].AppName != "two" || got[1].CommitMsg != "First" || got[0].TriggeredBy != "token:claude" {
		t.Errorf("unexpected list: %s", rr.Body)
	}
}

func TestReadFace(t *testing.T) {
	serve := func(fn http.HandlerFunc) Face {
		srv := httptest.NewServer(fn)
		defer srv.Close()
		return readFace(srv.URL)
	}

	page := serve(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte("<head><title>Moka &amp;\n Co</title><meta name=\"theme-color\" content=\"#ff5030\"></head>"))
	})
	if page != (Face{Kind: "page", Embed: true, Title: "Moka & Co", Color: "#ff5030"}) {
		t.Errorf("page: %+v", page)
	}

	framed := serve(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'")
		w.Header().Set("Content-Type", "text/html")
	})
	if framed.Embed {
		t.Error("a page that forbids framing must not be embedded")
	}

	api := serve(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(404)
		w.Write([]byte(`{"ok":true}`))
	})
	if api.Kind != "text" || api.Text != `{"ok":true}` || api.ErrorCode != 404 {
		t.Errorf("api: %+v", api)
	}

	if down := readFace("http://127.0.0.1:1/"); down.Kind != "" {
		t.Errorf("down: %+v", down)
	}
}

func TestDeployTriggerNamesTheToken(t *testing.T) {
	r := httptest.NewRequest("POST", "/api/apps/x/deploy", nil)
	if got := deployTrigger(r); got != "manual" {
		t.Errorf("dashboard: got %q", got)
	}
	r = r.WithContext(context.WithValue(r.Context(), tokenNameKey, "claude"))
	if got := deployTrigger(r); got != "token:claude" {
		t.Errorf("token: got %q", got)
	}
}
