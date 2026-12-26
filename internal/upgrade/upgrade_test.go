package upgrade

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNewer(t *testing.T) {
	cases := []struct {
		current, latest string
		want            bool
	}{
		{"v0.2.0", "v0.3.0", true},
		{"v0.2.0", "v0.2.1", true},
		{"v0.2.0", "v1.0.0", true},
		{"v0.3.0", "v0.3.0", false},
		{"v0.10.0", "v0.9.0", false},
		{"0.2.0", "v0.2.0", false},
		{"dev", "v0.2.0", true},
		{"v0.2.0", "garbage", false},
		{"v0.3.0-rc1", "v0.3.0", false},
	}
	for _, c := range cases {
		if got := Newer(c.current, c.latest); got != c.want {
			t.Errorf("Newer(%q, %q) = %v, want %v", c.current, c.latest, got, c.want)
		}
	}
}

// fakeRelease serves a latest-release API and release assets.
func fakeRelease(t *testing.T, tag string, bin []byte, sum string) {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/api/releases/latest", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"tag_name":%q}`, tag)
	})
	mux.HandleFunc("/dl/"+tag+"/checksums.txt", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "%s  flightdeck-linux-amd64\nffff  flightdeck-linux-arm64\n", sum)
	})
	mux.HandleFunc("/dl/"+tag+"/flightdeck-linux-amd64", func(w http.ResponseWriter, r *http.Request) {
		w.Write(bin)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	oldAPI, oldDL := APIBase, DownloadBase
	APIBase, DownloadBase = srv.URL+"/api", srv.URL+"/dl"
	t.Cleanup(func() { APIBase, DownloadBase = oldAPI, oldDL })
}

func TestLatestDownloadReplace(t *testing.T) {
	bin := []byte("#!/bin/sh\necho new\n")
	sum := sha256.Sum256(bin)
	fakeRelease(t, "v9.9.9", bin, hex.EncodeToString(sum[:]))

	tag, err := Latest(context.Background())
	if err != nil || tag != "v9.9.9" {
		t.Fatalf("Latest = %q, %v", tag, err)
	}

	got, err := Download(context.Background(), tag, "amd64")
	if err != nil {
		t.Fatalf("Download: %v", err)
	}

	path := filepath.Join(t.TempDir(), "flightdeck")
	if err := os.WriteFile(path, []byte("old"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := Replace(path, got); err != nil {
		t.Fatalf("Replace: %v", err)
	}
	after, _ := os.ReadFile(path)
	info, _ := os.Stat(path)
	if string(after) != string(bin) || info.Mode().Perm() != 0755 {
		t.Fatalf("replaced file = %q mode %v", after, info.Mode().Perm())
	}
	entries, _ := os.ReadDir(filepath.Dir(path))
	if len(entries) != 1 {
		t.Errorf("temp file left behind: %v", entries)
	}
}

func TestDownloadRejectsBadChecksum(t *testing.T) {
	fakeRelease(t, "v9.9.9", []byte("tampered"), strings.Repeat("0", 64))
	if _, err := Download(context.Background(), "v9.9.9", "amd64"); err == nil || !strings.Contains(err.Error(), "checksum mismatch") {
		t.Fatalf("expected checksum mismatch, got %v", err)
	}
}

func TestDownloadRejectsUnlistedAsset(t *testing.T) {
	fakeRelease(t, "v9.9.9", []byte("x"), "abc")
	if _, err := Download(context.Background(), "v9.9.9", "riscv64"); err == nil || !strings.Contains(err.Error(), "not listed") {
		t.Fatalf("expected unlisted asset error, got %v", err)
	}
}
