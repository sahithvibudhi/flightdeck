package process

import (
	"io"
	"os"
	"regexp"
	"strings"
	"time"
)

// CrashLooping reports whether an app has just crashed, or is up only
// because it was just restarted after a crash. Its status flips between
// running and restarting, which on its own looks healthy half the time.
func (m *Manager) CrashLooping(appID string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	p := m.procs[appID]
	return m.restarts[appID] > 0 && (p == nil || time.Since(p.startedAt) < stableUptime)
}

var (
	ansiCodes = regexp.MustCompile(`\x1b\[[0-9;]*[A-Za-z]`)
	errorLine = regexp.MustCompile(`(?i)(error|exception|panic:|fatal|cannot |can't |not found|denied|in use|no such file|missing|required|is not set)`)
)

const (
	reasonTail   = 16 << 10
	reasonMaxLen = 200
)

/*
CrashReason is the line in an app's log that most likely says why it
exited: the last unindented line that reads like an error, else the last
thing it printed. Empty when the log says nothing.
*/
func CrashReason(logPath string) string {
	f, err := os.Open(logPath)
	if err != nil {
		return ""
	}
	defer f.Close()
	if info, err := f.Stat(); err == nil && info.Size() > reasonTail {
		f.Seek(-reasonTail, io.SeekEnd)
	}
	data, err := io.ReadAll(f)
	if err != nil {
		return ""
	}
	return crashReason(string(data))
}

func crashReason(log string) string {
	last := ""
	lines := strings.Split(ansiCodes.ReplaceAllString(log, ""), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimRight(lines[i], " \r")
		if line == "" || strings.HasPrefix(line, "=== ") {
			continue
		}
		if last == "" {
			last = strings.TrimSpace(line)
		}
		if line[0] != ' ' && line[0] != '\t' && errorLine.MatchString(line) {
			return shorten(line)
		}
	}
	return shorten(last)
}

func shorten(s string) string {
	if r := []rune(s); len(r) > reasonMaxLen {
		return string(r[:reasonMaxLen]) + "..."
	}
	return s
}

// Names need an underscore, so words like ERROR don't match.
var missingEnvForms = []*regexp.Regexp{
	regexp.MustCompile(`KeyError: '([A-Z][A-Z0-9]*_[A-Z0-9_]+)'`),
	regexp.MustCompile(`\b([A-Z][A-Z0-9]*_[A-Z0-9_]+)\b.{0,40}(?:not set|unset|required|missing|undefined|not defined|not provided|must be set|empty)`),
	regexp.MustCompile(`(?i:missing|required|undefined|not set|must set|please set).{0,60}\b([A-Z][A-Z0-9]*_[A-Z0-9_]+)\b`),
}

// MissingEnv names the environment variable an error complains about, if
// it plainly is about one.
func MissingEnv(reason string) string {
	for _, re := range missingEnvForms {
		if m := re.FindStringSubmatch(reason); m != nil {
			return m[1]
		}
	}
	return ""
}
