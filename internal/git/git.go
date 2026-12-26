package git

import (
	"encoding/base64"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

/*
Clone fetches a repository into targetDir. An empty branch means the
repository's default. Credentials are passed to git through GIT_CONFIG_*
environment variables rather than embedded in the URL, so the token never
appears in the process list, the on-disk remote URL, or git's error
output.
*/
func Clone(repoURL, targetDir, branch, token string) error {
	args := []string{"clone", "--depth", "1"}
	if branch != "" {
		args = append(args, "--branch", branch)
	}
	_, err := run("", token, append(args, "--", repoURL, targetDir)...)
	return err
}

/*
Update brings a checkout to the tip of the given remote branch and
returns a line saying what changed. It follows the configured URL and
branch, not whatever the directory was first cloned from. Uncommitted
changes on the server are kept; git refuses if they conflict.
*/
func Update(dir, repoURL, branch, token string) (string, error) {
	before, _, _ := Head(dir)
	if _, err := run(dir, "", "remote", "set-url", "origin", repoURL); err != nil {
		return "", err
	}
	if _, err := run(dir, token, "fetch", "origin", branch); err != nil {
		return "", err
	}
	if _, err := run(dir, "", "checkout", "-B", branch, "FETCH_HEAD"); err != nil {
		return "", err
	}
	after, _, err := Head(dir)
	if err != nil {
		return "", err
	}
	if before == after {
		return "Already up to date.", nil
	}
	return fmt.Sprintf("Updated %.7s to %.7s", before, after), nil
}

// CurrentBranch returns the checked-out branch.
func CurrentBranch(dir string) (string, error) {
	return run(dir, "", "rev-parse", "--abbrev-ref", "HEAD")
}

// Reset moves the working tree to a specific commit. Used by rollback;
// a later deploy returns to the branch tip.
func Reset(dir, sha string) error {
	_, err := run(dir, "", "reset", "--hard", sha)
	return err
}

/*
Head returns the current commit's full SHA and subject line, so deploys
can record exactly what was shipped.
*/
func Head(dir string) (sha, subject string, err error) {
	out, err := run(dir, "", "log", "-1", "--format=%H%n%s")
	if err != nil {
		return "", "", err
	}
	sha, subject, _ = strings.Cut(out, "\n")
	return sha, subject, nil
}

func run(dir, token string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = gitEnv(token)
	out, err := cmd.CombinedOutput()
	text := redact(string(out), token)
	if err != nil {
		if text == "" {
			text = err.Error()
		}
		return "", fmt.Errorf("git %s failed: %s", args[0], text)
	}
	return text, nil
}

/*
NeedsAuth reports whether an error looks like a private (or misspelled)
repository. GitHub answers both the same way.
*/
func NeedsAuth(err error) bool {
	if err == nil {
		return false
	}
	for _, s := range []string{"could not read Username", "Authentication failed", "Repository not found", "returned error: 403", "Invalid username or token"} {
		if strings.Contains(err.Error(), s) {
			return true
		}
	}
	return false
}

func gitEnv(token string) []string {
	env := append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	if token == "" {
		return env
	}
	basic := base64.StdEncoding.EncodeToString([]byte("x-access-token:" + token))
	return append(env,
		"GIT_CONFIG_COUNT=1",
		"GIT_CONFIG_KEY_0=http.extraHeader",
		"GIT_CONFIG_VALUE_0=Authorization: Basic "+basic,
	)
}

func redact(out, token string) string {
	out = strings.TrimSpace(out)
	if token == "" {
		return out
	}
	return strings.ReplaceAll(out, token, "***")
}
