package setup

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

func TestEnsureSetupCode_StableAndPrivate(t *testing.T) {
	dir := t.TempDir()

	code, err := EnsureSetupCode(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`^[A-Z2-9]{4}-[A-Z2-9]{4}$`).MatchString(code) {
		t.Errorf("unexpected code format %q", code)
	}

	again, err := EnsureSetupCode(dir)
	if err != nil || again != code {
		t.Errorf("code changed across calls: %q then %q", code, again)
	}

	info, err := os.Stat(filepath.Join(dir, setupCodeFile))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Errorf("setup code file mode = %v, want 0600", info.Mode().Perm())
	}

	if !CheckSetupCode(dir, code) {
		t.Error("CheckSetupCode rejected the real code")
	}
	ClearSetupCode(dir)
	if CheckSetupCode(dir, code) {
		t.Error("CheckSetupCode accepted a code after it was cleared")
	}
}
