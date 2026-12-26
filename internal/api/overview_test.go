package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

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

// A deploy whose code needs a variable fails. Once the variable is set and
// the app restarted, that code is live and there is nothing left to report.
func TestFixingAFailedDeployWithARestart(t *testing.T) {
	h, db := setupAppsHandler(t)
	if err := system.InitMetricsTable(db); err != nil {
		t.Fatal(err)
	}
	h.pm.ListenTimeout = 300 * time.Millisecond

	repo := t.TempDir()
	commit := func(script, msg string) {
		os.WriteFile(filepath.Join(repo, "run.sh"), []byte(script), 0644)
		gitCmd(t, repo, "add", ".")
		gitCmd(t, repo, "commit", "-m", msg)
	}
	gitCmd(t, repo, "init", "-b", "main")
	commit("exec sleep 60", "v1")
	gitCmd(t, repo, "clone", repo, filepath.Join(h.dataDir, "apps", "web"))
	app, err := dbpkg.InsertApp(db, "web", "sh run.sh", "", "", 45901, filepath.Join(t.TempDir(), "web.log"),
		sql.NullString{String: "file://" + repo, Valid: true}, sql.NullString{String: "main", Valid: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { h.pm.StopApp(app.ID) })

	deploy := func() string {
		t.Helper()
		if _, _, err := h.runDeploy(app, "manual"); err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 200; i++ {
			time.Sleep(50 * time.Millisecond)
			if d, _ := dbpkg.LatestDeployment(db, app.ID); d != nil && d.Status != "running" {
				return d.Status
			}
		}
		t.Fatal("the deploy never finished")
		return ""
	}
	liveMsg := func() string {
		rr := httptest.NewRecorder()
		h.ListDeployments(rr, withURLParam(httptest.NewRequest("GET", "/", nil), "id", app.ID))
		var deps []deploymentResponse
		json.Unmarshal(rr.Body.Bytes(), &deps)
		for _, d := range deps {
			if d.Live {
				return d.CommitMsg
			}
		}
		return ""
	}
	problems := func() (out []Problem) {
		rr := httptest.NewRecorder()
		h.Status(rr, httptest.NewRequest("GET", "/api/status", nil))
		var st Status
		json.Unmarshal(rr.Body.Bytes(), &st)
		for _, p := range st.Problems {
			if p.App == "web" {
				out = append(out, p)
			}
		}
		return out
	}

	if got := deploy(); got != "success" || liveMsg() != "v1" {
		t.Fatalf("v1: %s, live %q", got, liveMsg())
	}
	commit(`[ -n "$FOO_KEY" ] || { echo "Error: FOO_KEY is not set"; exit 1; }; exec sleep 60`, "v2")
	if got := deploy(); got != "failed" || liveMsg() != "v2" {
		t.Fatalf("v2: %s, live %q", got, liveMsg())
	}
	if p := problems(); len(p) != 1 || p[0].MissingEnv != "FOO_KEY" {
		t.Fatalf("expected a missing FOO_KEY, got %+v", p)
	}

	dbpkg.ReplaceEnvs(db, app.ID, []dbpkg.Env{{Key: "FOO_KEY", Value: "x"}})
	if err := h.pm.RestartApp(app); err != nil {
		t.Fatal(err)
	}
	if p := problems(); len(p) != 0 {
		t.Errorf("expected no problems after the fix, got %+v", p)
	}
	if liveMsg() != "v2" {
		t.Errorf("v2 is what runs, but %q is shown as live", liveMsg())
	}

	// A build that fails leaves v2 serving, and that is still worth saying.
	db.Exec(`UPDATE apps SET build_cmd = 'exit 1' WHERE id = ?`, app.ID)
	app.BuildCmd = "exit 1"
	commit("exec sleep 60", "v3")
	if got := deploy(); got != "failed" || liveMsg() != "v2" {
		t.Errorf("v3: %s, live %q", got, liveMsg())
	}
	if p := problems(); len(p) != 1 || p[0].Down {
		t.Errorf("expected only a note about the failed deploy, got %+v", p)
	}

	// Neither does a restart, which would build v3.
	if err := h.pm.RestartApp(app); err == nil {
		t.Error("expected the failing build to fail the restart")
	}
	if !h.pm.IsRunning(app.ID) {
		t.Error("a restart whose build fails must leave the app up")
	}

	// Once it is stopped, the reason is the build, not an old line in its log.
	h.pm.StopApp(app.ID)
	if p := problems(); len(p) != 1 || !strings.Contains(p[0].Reason, "build") || p[0].MissingEnv != "" {
		t.Errorf("expected the failed build as the reason, got %+v", p)
	}
}

func TestRollbackTrigger(t *testing.T) {
	r := httptest.NewRequest("POST", "/", nil)
	if got := rollbackTrigger(r); got != "rollback" {
		t.Errorf("got %q", got)
	}
	r = r.WithContext(context.WithValue(r.Context(), tokenNameKey, "ci"))
	if got := rollbackTrigger(r); got != "rollback:token:ci" {
		t.Errorf("got %q", got)
	}
}
