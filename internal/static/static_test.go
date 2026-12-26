package static

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestHandler(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, ".git"), 0755)
	os.MkdirAll(filepath.Join(dir, "assets"), 0755)
	for name, body := range map[string]string{
		"index.html": "home", "a.css": "css", ".env": "SECRET=1", ".git/config": "x", "app.log": "log", "assets/x.js": "js",
	} {
		os.WriteFile(filepath.Join(dir, name), []byte(body), 0644)
	}
	h := Handler(dir)
	for path, want := range map[string]int{
		"/": 200, "/a.css": 200, "/some/page": 200, "/missing.js": 404,
		"/.env": 404, "/.git/config": 404, "/app.log": 404, "/x/../.env": 404, "/%2e%65nv": 404,
	} {
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, httptest.NewRequest("GET", path, nil))
		if rr.Code != want {
			t.Errorf("%s: got %d, want %d", path, rr.Code, want)
		}
	}

	// A directory without an index page must not list its files.
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest("GET", "/assets/", nil))
	if rr.Body.String() != "home" {
		t.Errorf("directory request returned %q", rr.Body.String())
	}
}
