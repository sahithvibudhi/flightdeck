package detect

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDir(t *testing.T) {
	cases := []struct {
		name  string
		files map[string]string
		want  Result
	}{
		{"empty", nil, Result{}},
		{"plain node", map[string]string{"package.json": `{"scripts":{"start":"node server.js"}}`},
			Result{"Node.js", "Node.js", "", "node server.js"}},
		{"next with lockfile", map[string]string{"package.json": `{"scripts":{"build":"next build","start":"next start"},"dependencies":{"next":"15"}}`, "package-lock.json": "{}"},
			Result{"Node.js", "Next.js", "npm ci && npm run build", "npm start"}},
		{"vite is static", map[string]string{"package.json": `{"scripts":{"build":"vite build"},"devDependencies":{"vite":"8"}}`},
			Result{"Node.js", "Vite", "npm install && npm run build", "flightdeck static dist"}},
		{"react-scripts start is a dev server", map[string]string{"package.json": `{"scripts":{"start":"react-scripts start","build":"react-scripts build"},"dependencies":{"react-scripts":"5"}}`},
			Result{"Node.js", "React", "npm install && npm run build", "flightdeck static build"}},
		{"pnpm pinned", map[string]string{"package.json": `{"packageManager":"pnpm@9.1.0+sha512.abc","scripts":{"start":"node ."}}`, "pnpm-lock.yaml": ""},
			Result{"Node.js", "Node.js", "npx --yes pnpm@9.1.0 install --frozen-lockfile", "node ."}},
		{"bun", map[string]string{"package.json": `{}`, "bun.lock": "", "index.ts": ""},
			Result{"Bun", "Bun", "bun install --frozen-lockfile", "bun index.ts"}},
		{"main file", map[string]string{"package.json": `{"main":"src/web.js"}`, "src/web.js": ""},
			Result{"Node.js", "Node.js", "", "node src/web.js"}},
		{"fastapi", map[string]string{"requirements.txt": "fastapi\nuvicorn", "main.py": "api = FastAPI()"},
			Result{"Python", "FastAPI", "python3 -m venv .venv && .venv/bin/pip install -r requirements.txt", ".venv/bin/python -m uvicorn main:api --host 0.0.0.0 --port $PORT"}},
		{"flask with gunicorn", map[string]string{"requirements.txt": "Flask\ngunicorn", "app.py": "app = Flask(__name__)"},
			Result{"Python", "Flask", "python3 -m venv .venv && .venv/bin/pip install -r requirements.txt", ".venv/bin/gunicorn --bind 0.0.0.0:$PORT app:app"}},
		{"flask with procfile", map[string]string{"requirements.txt": "flask", "app.py": "app = Flask(__name__)", "Procfile": "web: gunicorn app:app\nworker: x"},
			Result{"Python", "Flask", "python3 -m venv .venv && .venv/bin/pip install -r requirements.txt", ". .venv/bin/activate && gunicorn app:app"}},
		{"go cmd", map[string]string{"go.mod": "module x", "cmd/web/main.go": ""},
			Result{"Go", "Go", "go build -o app.bin ./cmd/web", "./app.bin"}},
		{"static", map[string]string{"index.html": ""},
			Result{"", "Static site", "", "flightdeck static ."}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			for name, content := range c.files {
				p := filepath.Join(dir, name)
				os.MkdirAll(filepath.Dir(p), 0755)
				os.WriteFile(p, []byte(content), 0644)
			}
			if got := Dir(dir); got != c.want {
				t.Errorf("\n got %+v\nwant %+v", got, c.want)
			}
		})
	}
}
