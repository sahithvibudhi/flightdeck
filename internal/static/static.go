/*
Package static is the small file server behind "flightdeck static", used
to run static sites as ordinary apps. App directories hold more than the
site (.git, .env, app.log), so those are never served.
*/
package static

import (
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
)

func Handler(dir string) http.Handler {
	files := http.FileServer(http.Dir(dir))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		clean := path.Clean("/" + r.URL.Path)
		for _, part := range strings.Split(clean, "/") {
			hidden := strings.HasPrefix(part, ".") && part != ".well-known"
			if hidden || part == "app.log" {
				http.NotFound(w, r)
				return
			}
		}

		info, err := os.Stat(filepath.Join(dir, clean))
		if err == nil && info.IsDir() {
			// No directory listings.
			_, err = os.Stat(filepath.Join(dir, clean, "index.html"))
		}
		if err != nil {
			// A path without an extension is a page: let single-page apps
			// route it. A missing asset stays a 404.
			index := filepath.Join(dir, "index.html")
			if _, statErr := os.Stat(index); statErr != nil || path.Ext(clean) != "" {
				http.NotFound(w, r)
				return
			}
			http.ServeFile(w, r, index)
			return
		}
		files.ServeHTTP(w, r)
	})
}
