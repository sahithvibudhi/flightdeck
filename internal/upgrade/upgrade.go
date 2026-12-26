// Package upgrade replaces the running binary with the latest GitHub
// release, verifying it against the release's checksums.txt.
package upgrade

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Overridable in tests.
var (
	APIBase      = "https://api.github.com/repos/sahithvibudhi/flightdeck"
	DownloadBase = "https://github.com/sahithvibudhi/flightdeck/releases/download"
	client       = &http.Client{Timeout: 5 * time.Minute}
)

// Latest returns the tag of the newest published release.
func Latest(ctx context.Context) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, APIBase+"/releases/latest", nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("check latest release: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("check latest release: GitHub returned %s", resp.Status)
	}
	var rel struct {
		TagName string `json:"tag_name"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&rel); err != nil {
		return "", fmt.Errorf("check latest release: %w", err)
	}
	if rel.TagName == "" {
		return "", fmt.Errorf("check latest release: no tag in response")
	}
	return rel.TagName, nil
}

/*
Newer reports whether latest is a newer version than current. Tags are
vMAJOR.MINOR.PATCH; a development build ("dev" or anything unparsable)
is treated as older than any release.
*/
func Newer(current, latest string) bool {
	l, ok := parse(latest)
	if !ok {
		return false
	}
	c, ok := parse(current)
	if !ok {
		return true
	}
	for i := range l {
		if l[i] != c[i] {
			return l[i] > c[i]
		}
	}
	return false
}

func parse(v string) ([3]int, bool) {
	var out [3]int
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	if i := strings.IndexAny(v, "-+"); i >= 0 {
		v = v[:i]
	}
	parts := strings.Split(v, ".")
	if len(parts) != 3 {
		return out, false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return out, false
		}
		out[i] = n
	}
	return out, true
}

// AssetName is the release file for a Linux architecture.
func AssetName(arch string) string {
	return "flightdeck-linux-" + arch
}

/*
Download fetches the release binary for arch and checks it against the
release's checksums.txt. A missing or mismatched checksum is an error:
an unverified binary is never returned.
*/
func Download(ctx context.Context, tag, arch string) ([]byte, error) {
	asset := AssetName(arch)

	sums, err := fetch(ctx, fmt.Sprintf("%s/%s/checksums.txt", DownloadBase, tag), 1<<20)
	if err != nil {
		return nil, err
	}
	want := ""
	sc := bufio.NewScanner(bytes.NewReader(sums))
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) == 2 && strings.TrimPrefix(fields[1], "*") == asset {
			want = strings.ToLower(fields[0])
		}
	}
	if want == "" {
		return nil, fmt.Errorf("%s is not listed in checksums.txt for %s", asset, tag)
	}

	bin, err := fetch(ctx, fmt.Sprintf("%s/%s/%s", DownloadBase, tag, asset), 200<<20)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(bin)
	if got := hex.EncodeToString(sum[:]); got != want {
		return nil, fmt.Errorf("checksum mismatch for %s: expected %s, got %s", asset, want, got)
	}
	return bin, nil
}

func fetch(ctx context.Context, url string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("download %s: %w", url, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download %s: %s", url, resp.Status)
	}
	return io.ReadAll(io.LimitReader(resp.Body, limit))
}

/*
Replace swaps the file at path for data atomically: the new binary is
written next to it and renamed over it, so a crash mid-upgrade leaves
either the old binary or the new one, never half of one. The running
process keeps its old inode until it restarts.
*/
func Replace(path string, data []byte) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".flightdeck-upgrade-*")
	if err != nil {
		return fmt.Errorf("write new binary next to %s: %w", path, err)
	}
	defer os.Remove(tmp.Name())

	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(0755); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
