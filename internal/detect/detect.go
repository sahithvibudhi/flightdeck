/*
Package detect looks at an app's source and suggests how to build and
run it, so a first deploy needs nothing but a repository URL. The result
is only ever a suggestion shown in an editable form.
*/
package detect

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

type Result struct {
	// Runtime is the name used by the runtime installer ("Node.js",
	// "Python", ...), empty when the app needs none.
	Runtime string `json:"runtime"`
	// Label is what to call the app in the UI, e.g. "Next.js".
	Label string `json:"label"`
	Build string `json:"build_command"`
	Start string `json:"start_command"`
}

// Dir inspects a directory. The zero Result means nothing was recognized.
func Dir(dir string) Result {
	s := source(dir)
	var r Result
	switch {
	case s.has("package.json"):
		r = s.node()
	case s.has("deno.json"), s.has("deno.jsonc"):
		r = Result{Runtime: "Deno", Label: "Deno"}
		if strings.Contains(s.read("deno.json")+s.read("deno.jsonc"), `"start"`) {
			r.Start = "deno task start"
		}
	case s.has("requirements.txt"), s.has("pyproject.toml"), s.has("manage.py"):
		r = s.python()
	case s.has("go.mod"):
		r = s.golang()
	case s.has("index.html"):
		return Result{Label: "Static site", Start: "flightdeck static ."}
	}

	// A Procfile is the author saying exactly how to run it.
	if web := procfileWeb(s.read("Procfile")); web != "" {
		if r.Runtime == "Python" {
			web = ". .venv/bin/activate && " + web
		}
		r.Start = web
	}
	return r
}

type source string

func (s source) has(name string) bool {
	info, err := os.Stat(filepath.Join(string(s), name))
	return err == nil && !info.IsDir()
}

func (s source) read(name string) string {
	b, _ := os.ReadFile(filepath.Join(string(s), name))
	return string(b)
}

func (s source) node() Result {
	var pkg struct {
		Main            string            `json:"main"`
		Scripts         map[string]string `json:"scripts"`
		Dependencies    map[string]string `json:"dependencies"`
		DevDependencies map[string]string `json:"devDependencies"`
		PackageManager  string            `json:"packageManager"`
	}
	json.Unmarshal([]byte(s.read("package.json")), &pkg)

	dep := func(name string) bool {
		_, a := pkg.Dependencies[name]
		_, b := pkg.DevDependencies[name]
		return a || b
	}

	r := Result{Runtime: "Node.js", Label: "Node.js"}
	run := "npm run"
	switch {
	case s.has("bun.lock"), s.has("bun.lockb"):
		r.Runtime, r.Label = "Bun", "Bun"
		r.Build, run = "bun install --frozen-lockfile", "bun run"
	case s.has("pnpm-lock.yaml"):
		pnpm := "npx --yes " + pinned(pkg.PackageManager, "pnpm")
		r.Build, run = pnpm+" install --frozen-lockfile", pnpm+" run"
	case s.has("yarn.lock"):
		yarn := "npx --yes yarn"
		r.Build, run = yarn+" install --frozen-lockfile", yarn+" run"
	case s.has("package-lock.json"):
		r.Build = "npm ci"
	case len(pkg.Dependencies)+len(pkg.DevDependencies) > 0:
		r.Build = "npm install"
	}
	if pkg.Scripts["build"] != "" {
		if r.Build != "" {
			r.Build += " && "
		}
		r.Build += run + " build"
	}

	for _, f := range []struct{ dep, label string }{
		{"next", "Next.js"}, {"nuxt", "Nuxt"}, {"astro", "Astro"}, {"@remix-run/node", "Remix"},
		{"@sveltejs/kit", "SvelteKit"}, {"react-scripts", "React"}, {"vite", "Vite"},
		{"@nestjs/core", "NestJS"}, {"express", "Express"},
	} {
		if dep(f.dep) {
			r.Label = f.label
			break
		}
	}

	if pkg.Scripts["start"] != "" && !devServer(pkg.Scripts["start"]) {
		r.Start = "npm start"
		if r.Runtime == "Bun" {
			r.Start = "bun run start"
		}
		// A plain node script runs as is: a package manager that stays
		// around as its parent can cost more memory than the app.
		if script := pkg.Scripts["start"]; strings.HasPrefix(script, "node ") && pkg.Scripts["prestart"] == "" && r.Runtime != "Bun" {
			r.Start = script
		}
		return r
	}
	// No server of its own: serve what the build produced.
	if pkg.Scripts["build"] != "" {
		switch {
		case dep("react-scripts"):
			r.Start = "flightdeck static build"
			return r
		case dep("vite") && !dep("@sveltejs/kit"), dep("astro") && !dep("@astrojs/node"):
			r.Start = "flightdeck static dist"
			return r
		}
	}
	exe := "node"
	if r.Runtime == "Bun" {
		exe = "bun"
	}
	for _, f := range []string{pkg.Main, "server.js", "index.js", "app.js", "server.mjs", "index.ts"} {
		if f != "" && s.has(f) && (exe == "bun" || !strings.HasSuffix(f, ".ts")) {
			r.Start = exe + " " + f
			return r
		}
	}
	if s.has("index.html") {
		r.Start = "flightdeck static ."
	}
	return r
}

// devServer spots start scripts that run a development server.
func devServer(script string) bool {
	return strings.HasPrefix(script, "react-scripts start") || script == "vite" || script == "astro dev"
}

// pinned turns package.json's "pnpm@9.1.0+sha512..." into "pnpm@9.1.0".
func pinned(field, name string) string {
	if strings.HasPrefix(field, name+"@") {
		v, _, _ := strings.Cut(field, "+")
		if regexp.MustCompile(`^[a-z]+@[0-9A-Za-z.\-]+$`).MatchString(v) {
			return v
		}
	}
	return name
}

var fastAPIVar = regexp.MustCompile(`(?m)^(\w+)\s*=\s*FastAPI\(`)
var flaskVar = regexp.MustCompile(`(?m)^(\w+)\s*=\s*Flask\(`)

// wants reports whether the Python project lists a package.
func (s source) wants(pkg string) bool {
	return strings.Contains(strings.ToLower(s.read("requirements.txt")+s.read("pyproject.toml")), pkg)
}

func (s source) python() Result {
	r := Result{Runtime: "Python", Label: "Python"}
	const bin = ".venv/bin/"
	r.Build = "python3 -m venv .venv"
	switch {
	case s.has("requirements.txt"):
		r.Build += " && " + bin + "pip install -r requirements.txt"
	case s.has("pyproject.toml"):
		r.Build += " && " + bin + "pip install ."
	}

	if s.has("manage.py") {
		r.Label = "Django"
		r.Start = bin + "python manage.py runserver 0.0.0.0:$PORT"
		if wsgi, _ := filepath.Glob(filepath.Join(string(s), "*", "wsgi.py")); len(wsgi) == 1 &&
			s.wants("gunicorn") {
			r.Start = bin + "gunicorn --bind 0.0.0.0:$PORT " + filepath.Base(filepath.Dir(wsgi[0])) + ".wsgi"
		}
		return r
	}
	for _, f := range []string{"main.py", "app.py", "server.py"} {
		if !s.has(f) {
			continue
		}
		module, code := strings.TrimSuffix(f, ".py"), s.read(f)
		if m := fastAPIVar.FindStringSubmatch(code); m != nil {
			r.Label = "FastAPI"
			r.Start = bin + "python -m uvicorn " + module + ":" + m[1] + " --host 0.0.0.0 --port $PORT"
		} else if m := flaskVar.FindStringSubmatch(code); m != nil {
			r.Label = "Flask"
			r.Start = bin + "flask --app " + module + " run --host 0.0.0.0 --port $PORT"
			if s.wants("gunicorn") {
				r.Start = bin + "gunicorn --bind 0.0.0.0:$PORT " + module + ":" + m[1]
			}
		} else {
			r.Start = bin + "python " + f
		}
		return r
	}
	return r
}

func (s source) golang() Result {
	r := Result{Runtime: "Go", Label: "Go"}
	pkg := ""
	if mains, _ := filepath.Glob(filepath.Join(string(s), "*.go")); len(mains) > 0 {
		pkg = "."
	} else if cmds, _ := filepath.Glob(filepath.Join(string(s), "cmd", "*", "main.go")); len(cmds) == 1 {
		pkg = "./cmd/" + filepath.Base(filepath.Dir(cmds[0]))
	}
	if pkg != "" {
		r.Build = "go build -o app.bin " + pkg
		r.Start = "./app.bin"
	}
	return r
}

func procfileWeb(text string) string {
	for _, line := range strings.Split(text, "\n") {
		if cmd, ok := strings.CutPrefix(strings.TrimSpace(line), "web:"); ok {
			return strings.TrimSpace(cmd)
		}
	}
	return ""
}
