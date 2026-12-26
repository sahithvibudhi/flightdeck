package api

import (
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/sahithvibudhi/flightdeck/internal/detect"
	"github.com/sahithvibudhi/flightdeck/internal/git"
)

type detectResponse struct {
	detect.Result
	Branch string `json:"branch"`
	// RuntimeReady is false when the server still needs Runtime installed.
	RuntimeReady bool `json:"runtime_ready"`
	Empty        bool `json:"empty"`
}

/*
Detect suggests build and start commands for a source that isn't an app
yet: a repository URL, a directory on the server, or an uploaded zip.
*/
func (h *AppsHandler) Detect(w http.ResponseWriter, r *http.Request) {
	tmp, err := os.MkdirTemp("", "flightdeck-detect-")
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to create temp directory"})
		return
	}
	defer os.RemoveAll(tmp)

	dir, branch := filepath.Join(tmp, "src"), ""

	if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/") {
		if status, err := receiveZip(r, dir); err != nil {
			writeJSON(w, status, map[string]string{"error": err.Error()})
			return
		}
	} else {
		var req struct {
			RepoURL string `json:"repo_url"`
			Branch  string `json:"branch"`
			WorkDir string `json:"work_dir"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || (req.RepoURL == "") == (req.WorkDir == "") {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "send either repo_url or work_dir"})
			return
		}
		if req.WorkDir != "" {
			if err := checkWorkDir(req.WorkDir); err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
				return
			}
			dir = req.WorkDir
		} else {
			if err := git.Clone(req.RepoURL, dir, req.Branch, h.gitToken()); err != nil {
				writeCloneError(w, err)
				return
			}
			branch, _ = git.CurrentBranch(dir)
		}
	}

	res := detect.Dir(dir)
	writeJSON(w, http.StatusOK, detectResponse{Result: res, Branch: branch, RuntimeReady: runtimeReady(res.Runtime), Empty: isEmpty(dir)})
}

func isEmpty(dir string) bool {
	entries, err := os.ReadDir(dir)
	return err == nil && (len(entries) == 0 || len(entries) == 1 && entries[0].Name() == ".git")
}

// writeCloneError tells the UI when a token would help, so it can ask for
// one on the spot.
func writeCloneError(w http.ResponseWriter, err error) {
	if git.NeedsAuth(err) {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]interface{}{
			"error":      "Can't read this repository. Check the URL, or add a GitHub token if it is private.",
			"needs_auth": true,
		})
		return
	}
	writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": err.Error()})
}

func runtimeReady(name string) bool {
	switch name {
	case "":
		return true
	case "Python":
		// Debian and Ubuntu ship python3 without the venv module.
		return exec.Command("python3", "-c", "import venv, ensurepip").Run() == nil
	case "Node.js":
		// Distro packages can install node without npm.
		_, err := exec.LookPath("npm")
		return err == nil
	default:
		_, err := exec.LookPath(strings.ToLower(name))
		return err == nil
	}
}
