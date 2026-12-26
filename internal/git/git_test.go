package git

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func gitCmd(t *testing.T, dir string, args ...string) {
	t.Helper()
	args = append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %s", args, out)
	}
}

func commit(t *testing.T, dir, file, content string) {
	t.Helper()
	os.WriteFile(filepath.Join(dir, file), []byte(content), 0644)
	gitCmd(t, dir, "add", ".")
	gitCmd(t, dir, "commit", "-m", content)
}

func TestCloneAndUpdate(t *testing.T) {
	src := t.TempDir()
	gitCmd(t, src, "init", "-b", "trunk")
	commit(t, src, "f", "one")
	gitCmd(t, src, "branch", "dev")

	url := "file://" + src
	dir := filepath.Join(t.TempDir(), "app")
	if err := Clone(url, dir, "", ""); err != nil {
		t.Fatal(err)
	}
	if b, _ := CurrentBranch(dir); b != "trunk" {
		t.Errorf("expected the default branch, got %q", b)
	}

	expect := func(branch, want string) {
		t.Helper()
		if _, err := Update(dir, url, branch, ""); err != nil {
			t.Fatal(err)
		}
		if _, msg, _ := Head(dir); msg != want {
			t.Errorf("on %s: got commit %q, want %q", branch, msg, want)
		}
	}

	commit(t, src, "f", "two")
	expect("trunk", "two")

	// Switching the configured branch must actually switch.
	gitCmd(t, src, "checkout", "dev")
	commit(t, src, "f", "dev work")
	expect("dev", "dev work")
	expect("trunk", "two")

	// Rolling back and deploying again returns to the tip.
	sha, _, _ := Head(dir)
	expect("dev", "dev work")
	if err := Reset(dir, sha); err != nil {
		t.Fatal(err)
	}
	expect("dev", "dev work")

	// Files changed on the server survive an unrelated update.
	os.WriteFile(filepath.Join(dir, "f"), []byte("edited on server"), 0644)
	commit(t, src, "other", "add other")
	expect("dev", "add other")
	if b, _ := os.ReadFile(filepath.Join(dir, "f")); string(b) != "edited on server" {
		t.Errorf("server edit lost: %q", b)
	}
}
