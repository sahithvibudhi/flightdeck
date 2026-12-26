package process

import (
	"bytes"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sahithvibudhi/flightdeck/internal/db"
	"github.com/sahithvibudhi/flightdeck/internal/testutil"
)

func setupDeploy(t *testing.T, startCmd, buildCmd string) (*Manager, *sql.DB, *db.App) {
	t.Helper()
	database := testutil.NewTestDB(t)
	dir := t.TempDir()
	app, err := db.InsertApp(database, "web", startCmd, buildCmd, dir, 45871, filepath.Join(t.TempDir(), "web.log"), sql.NullString{}, sql.NullString{})
	if err != nil {
		t.Fatal(err)
	}
	m := NewManager(database, t.TempDir())
	m.ListenTimeout = 500 * time.Millisecond
	t.Cleanup(func() { m.StopApp(app.ID) })
	return m, database, app
}

func (m *Manager) pid(appID string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	if p := m.procs[appID]; p != nil {
		return p.pid
	}
	return 0
}

func TestDeploy_FailedBuildKeepsOldProcess(t *testing.T) {
	m, _, app := setupDeploy(t, "exec sleep 60", "")
	if err := m.DeployRestart(app, nil); err != nil {
		t.Fatal(err)
	}
	before := m.pid(app.ID)

	app.BuildCmd = "exit 1"
	if err := m.DeployRestart(app, nil); err == nil {
		t.Fatal("expected the failing build to fail the deploy")
	}
	if after := m.pid(app.ID); after != before || !pidAlive(before) {
		t.Errorf("old process should still be running: before=%d after=%d", before, after)
	}
}

func TestDeploy_OldProcessServesDuringBuild(t *testing.T) {
	m, _, app := setupDeploy(t, "exec sleep 60", "")
	if err := m.DeployRestart(app, nil); err != nil {
		t.Fatal(err)
	}
	before := m.pid(app.ID)

	app.BuildCmd = "sleep 1"
	done := make(chan error, 1)
	go func() { done <- m.DeployRestart(app, nil) }()
	time.Sleep(500 * time.Millisecond)
	if !pidAlive(before) {
		t.Error("old process stopped before the build finished")
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if m.pid(app.ID) == before {
		t.Error("deploy did not replace the process")
	}
}

func TestDeploy_ExitRightAfterStartFails(t *testing.T) {
	m, _, app := setupDeploy(t, "exit 3", "")
	if err := m.DeployRestart(app, nil); !errors.Is(err, errExited) {
		t.Fatalf("expected errExited, got %v", err)
	}
}

func TestDeploy_NotListeningIsNoted(t *testing.T) {
	m, _, app := setupDeploy(t, "exec sleep 60", "")
	var log bytes.Buffer
	if err := m.DeployRestart(app, &log); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(log.String(), "nothing is listening") {
		t.Errorf("expected a note about the port, got:\n%s", log.String())
	}
}

func TestStart_LeavesUserEnvFileAlone(t *testing.T) {
	m, database, app := setupDeploy(t, "exec sleep 60", "")
	envFile := filepath.Join(app.WorkDir, ".env")
	os.WriteFile(envFile, []byte("DB_PASSWORD=precious\n"), 0600)
	db.ReplaceEnvs(database, app.ID, []db.Env{{Key: "A", Value: "1"}})

	if err := m.StartApp(app); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(envFile); string(b) != "DB_PASSWORD=precious\n" {
		t.Errorf(".env was changed to %q", b)
	}
}

func TestDeploy_StatusStaysRunning(t *testing.T) {
	m, database, app := setupDeploy(t, "exec sleep 60", "")
	m.ListenTimeout = 10 * time.Millisecond
	for i := range 20 {
		if err := m.DeployRestart(app, nil); err != nil {
			t.Fatal(err)
		}
		time.Sleep(20 * time.Millisecond)
		if got, _ := db.GetApp(database, app.ID); got.Status != "running" {
			t.Fatalf("deploy %d: status %q while the app runs", i, got.Status)
		}
	}
}

// After flightdeck restarts it no longer owns its apps' processes, only
// their PIDs. Stopping one must still be quick, or a deploy means downtime.
func TestDeploy_AdoptedProcessStopsQuickly(t *testing.T) {
	m, database, app := setupDeploy(t, "exec sleep 60", "")
	if err := m.StartApp(app); err != nil {
		t.Fatal(err)
	}
	m2 := NewManager(database, t.TempDir())
	if err := m2.RestoreRunning(); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if err := m2.StopApp(app.ID); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d > time.Second {
		t.Errorf("stopping an adopted process took %s", d)
	}
}
