package process

import (
	"testing"
	"time"
)

// Between a crash and its restart an app must never look like nothing is
// wrong: it is either up from before the crash, or known to be crashing.
func TestCrashLooping_HasNoGap(t *testing.T) {
	m, _, app := setupDeploy(t, "sleep 0.2; exit 1", "")
	if err := m.startApp(app); err != nil {
		t.Fatal(err)
	}
	crashed := false
	for end := time.Now().Add(2 * time.Second); time.Now().Before(end); {
		looping := m.CrashLooping(app.ID)
		if crashed && !looping {
			t.Fatal("the crash loop was not reported for a moment")
		}
		m.mu.Lock()
		gone := m.procs[app.ID] == nil
		counted := m.restarts[app.ID] > 0
		m.mu.Unlock()
		if gone && !counted {
			t.Fatal("the app was gone before its crash was counted")
		}
		crashed = crashed || looping
	}
	if !crashed {
		t.Fatal("the crash loop was never reported")
	}
	m.StopApp(app.ID)
	if m.CrashLooping(app.ID) {
		t.Error("a stopped app is not crashing")
	}
}
