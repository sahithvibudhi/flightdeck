package api

import (
	"fmt"
	"html"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/sahithvibudhi/flightdeck/internal/db"
	"github.com/sahithvibudhi/flightdeck/internal/system"
)

/*
Face is what the dashboard needs to picture an app: whether its home page
may be shown in a frame, and what to draw when it can't be.
*/
type Face struct {
	// Kind is "page", "text" for APIs and the like, or "" when the app
	// didn't answer.
	Kind      string `json:"kind"`
	Embed     bool   `json:"embed"`
	Title     string `json:"title,omitempty"`
	Color     string `json:"color,omitempty"`
	Text      string `json:"text,omitempty"`
	ErrorCode int    `json:"error_code,omitempty"`
}

var (
	titleTag   = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)
	themeColor = regexp.MustCompile(`(?i)<meta[^>]+name=["']theme-color["'][^>]+content=["'](#[0-9a-f]{3,8})["']`)
)

// The app's own port is asked directly, and redirects are not followed, so
// this never makes the server fetch anything but the app.
var faceClient = &http.Client{
	Timeout:       3 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func (h *AppsHandler) Face(w http.ResponseWriter, r *http.Request) {
	app, err := db.GetApp(h.database, chi.URLParam(r, "id"))
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "app not found"})
		return
	}
	if app.Status != "running" {
		writeJSON(w, http.StatusOK, Face{})
		return
	}
	writeJSON(w, http.StatusOK, readFace(fmt.Sprintf("http://localhost:%d/", app.EffectivePort())))
}

func readFace(url string) Face {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return Face{}
	}
	req.Header.Set("Accept", "text/html,*/*")
	req.Header.Set("User-Agent", "flightdeck")
	resp, err := faceClient.Do(req)
	if err != nil {
		return Face{}
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))

	face := Face{Kind: "text", Embed: mayEmbed(resp.Header)}
	if resp.StatusCode >= 400 {
		// An error page is better told in words, and a 401 in a frame would ask
		// for a password.
		face.Embed = false
		face.ErrorCode = resp.StatusCode
	}
	kind := resp.Header.Get("Content-Type")
	switch {
	case strings.HasPrefix(kind, "text/html"), resp.StatusCode >= 300 && resp.StatusCode < 400:
		face.Kind = "page"
		if m := titleTag.FindSubmatch(body); m != nil {
			face.Title = clip(strings.Join(strings.Fields(html.UnescapeString(string(m[1]))), " "), 80)
		}
		if m := themeColor.FindSubmatch(body); m != nil {
			face.Color = string(m[1])
		}
	case strings.HasPrefix(kind, "text/"), strings.Contains(kind, "json"):
		face.Text = clip(strings.TrimSpace(strings.ToValidUTF8(string(body), "")), 300)
	}
	return face
}

// mayEmbed reports whether browsers will show the page in a frame on
// another site.
func mayEmbed(h http.Header) bool {
	if h.Get("X-Frame-Options") != "" {
		return false
	}
	return !strings.Contains(strings.ToLower(strings.Join(h.Values("Content-Security-Policy"), ";")), "frame-ancestors")
}

func clip(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

// Metrics returns what the app used over the last hour.
func (h *AppsHandler) Metrics(w http.ResponseWriter, r *http.Request) {
	app, err := db.GetApp(h.database, chi.URLParam(r, "id"))
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "app not found"})
		return
	}
	samples, err := system.AppHistory(h.database, app.ID)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to read metrics"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"samples": samples})
}
