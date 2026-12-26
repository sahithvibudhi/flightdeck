# flightdeck

[![CI](https://github.com/sahithvibudhi/flightdeck/actions/workflows/ci.yml/badge.svg)](https://github.com/sahithvibudhi/flightdeck/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/sahithvibudhi/flightdeck?include_prereleases)](https://github.com/sahithvibudhi/flightdeck/releases)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)
[![Go Report Card](https://goreportcard.com/badge/github.com/sahithvibudhi/flightdeck)](https://goreportcard.com/report/github.com/sahithvibudhi/flightdeck)

One binary. One command. Your VPS, under control.

Flightdeck is a control plane for indie developers who deploy to a VPS. Install it on a $5 server, open the dashboard, and deploy apps with automatic SSL, push-to-deploy webhooks, zero-downtime restarts, and crash recovery. No Docker required.

```bash
curl -sSL https://raw.githubusercontent.com/sahithvibudhi/flightdeck/main/scripts/install.sh | sudo bash
```

Open the link it prints, choose a password, and paste a Git repository. Flightdeck works out how to build and run it, and gives it a working address.

![flightdeck demo: set a password, paste a repository, watch it build, see it live, then fix a crash](docs/screenshots/demo.webp)

## Why flightdeck?

Most deployment tools assume you're running Kubernetes, or Docker, or a managed platform that costs $20/month per app. Coolify, great as it is, wants 2 CPUs and 2 GB of RAM before your apps start, because the platform itself is a PHP app plus PostgreSQL plus Redis plus workers. If you're an indie hacker shipping a side project on a cheap VPS, the platform shouldn't be your biggest tenant.

Flightdeck is one **single static binary** that idles at about **15 MB of RAM**. Caddy, the web server in front of your apps, adds roughly 30 to 45 MB. Your 512 MB VPS stays yours.

**No Docker.** This is intentional. Docker adds memory overhead, image build times, and complexity that doesn't pay off when you're running a few apps on a small server. Flightdeck runs your code directly, the same way you'd run it if you SSH'd in and typed `node server.js`.

**No lock-in, no platform risk.** Everything lives in SQLite next to a single binary. Your apps are plain OS processes: if flightdeck stops, crashes, or is upgraded, **your apps keep serving traffic**. Flightdeck re-adopts the running processes when it comes back. If you stop using flightdeck entirely, your apps are still just processes on your server.

**Small attack surface.** One Go binary, one SQLite file, Caddy for TLS. No exposed database, no queue, no PHP runtime. Login is rate-limited, webhooks are HMAC-signed, and first-run setup needs a one-time code from the server, so nobody who finds your IP first can claim it. The setup endpoint permanently closes after first use.

## How it compares

| | flightdeck | Coolify | Dokploy | Kamal | Piku |
|---|---|---|---|---|---|
| Platform footprint (idle) | **~15 MB RAM**, plus ~30-45 MB for Caddy | 500-700 MB RAM | ~350 MB RAM | none (CLI) | minimal |
| Requires Docker | **No** | Yes | Yes | Yes | No |
| Web dashboard | **Yes** | Yes | Yes | No | No |
| Install | 1 command + browser | 1 command | 1 command | Ruby gem + config | git hooks setup |
| Zero-downtime deploys | **Yes** (health-checked) | Partial | Yes | Yes | No |
| Push-to-deploy webhooks | **Yes** | Yes | Yes | No (CLI push) | git push |
| Apps survive platform restart | **Yes** (process adoption) | Containers keep running | Containers keep running | Yes | Yes |
| Automatic SSL | **Yes** (Caddy) | Yes (Traefik/Caddy) | Yes (Traefik) | Yes (kamal-proxy) | Yes (acme.sh) |
| Minimum server | **512 MB** | 2 GB | 1 GB | any | 256 MB |

If you want 280+ one-click services, teams, and multi-server orchestration, use Coolify. It's excellent at that scale. Flightdeck is for the other case: a couple of apps, one cheap VPS, and no patience for platform overhead.

## What it does

- **Works with your coding agent**: flightdeck is an MCP server, so Claude Code or Cursor can put a repo online, check on the server, read logs, roll back, and debug for you. Connect it from the Agents page in one copy-paste ([docs](docs/MCP.md))
- **Paste a repo and go**: flightdeck detects Node, Next.js, Vite, Python (Django, FastAPI, Flask), Go, Bun, Deno, and static sites, and fills in the build and start commands. Zip uploads and folders already on the server work too
- **An address right away**: every app is served at `http://<app>.<server-ip>.sslip.io` before you touch DNS ([sslip.io](https://sslip.io) is a free public DNS service that turns the name into your IP)
- **Push-to-deploy**: every app gets an HMAC-signed webhook URL; a push to the app's branch pulls, rebuilds, restarts
- **Zero-downtime deploys**: set a health check path and deploys start the new process, wait for it to pass, switch traffic, then stop the old one
- **Live deploy logs**: watch pull, build, health check, and traffic switch stream stage by stage while a deploy runs; every deployment keeps its full log
- **Safe deploys**: the build runs while the old version keeps serving, and a failed build changes nothing
- **One-click rollback** to any previous successful deployment
- **Crash recovery**: processes that die are restarted with exponential backoff. When one keeps crashing, the dashboard, the command line, and your agent all say what its log says, which variable is missing, and which version last worked
- **Automatic SSL** via Caddy reverse proxy: add a domain and certificates just work
- **Live logs** streamed to the dashboard over SSE, with filtering, follow/pause, and download
- **Deployment history** showing what triggered each deploy, the commit, duration, and which one is serving right now
- **Notifications** to Discord, Telegram, or any webhook on deploy success, failure, and crashes
- **Environment variables** per app, managed from the UI
- **Build commands** like `npm install && npm run build` before start
- **Process control**: start, stop, restart from the dashboard; stop reaches the whole process group
- **One look tells you**: whether everything is up, what isn't, and an hour of CPU and memory for the server and each app
- **Runtime management**: detect and install Node, Python, Go, Bun, Deno, Caddy, and git from the Server page
- **Survives itself**: flightdeck restarts and upgrades never touch your running apps

## Screenshots

Each app is a window onto its real page. The hills are the server's CPU over the last hour, with a dot for every deploy. A calm sky means nothing needs you:

![home page with five apps](docs/screenshots/home.jpg)

When visitors can't reach an app the sky turns red, and the page shows what the app's log says and how to fix it:

![an app that is down because a variable is missing, with a field to set it](docs/screenshots/crash.jpg)

Paste a repository, and flightdeck reads it and fills in the rest:

![new app form with detected commands](docs/screenshots/new-app.jpg)

An app's page:

![app page with its live site, memory, CPU, and deploys](docs/screenshots/app.jpg)

There is a light theme too:

![home page in the light theme](docs/screenshots/home-light.jpg)

## Let your AI do it

Paste this into Claude Code or any agent that can use a terminal:

```text
Install flightdeck on my server (ssh root@SERVER_IP) with
curl -sSL https://raw.githubusercontent.com/sahithvibudhi/flightdeck/main/scripts/install.sh | bash
Send me the setup link it prints and wait until I have chosen a password.
Then run "flightdeck connect admin" on the server, run the command it prints
here, and use it to put https://github.com/me/my-app online.
```

After that, plain requests work: "is everything OK on my server?", "deploy the api", "why is the blog down?". See [MCP](docs/MCP.md) for what an agent can do and how to limit it.

## Install

```bash
curl -sSL https://raw.githubusercontent.com/sahithvibudhi/flightdeck/main/scripts/install.sh | sudo bash
```

The installer downloads the binary for your architecture (amd64/arm64), verifies its checksum, installs git and Caddy, sets up a systemd service, and starts it. Finish setup in the browser with the link it prints (`sudo flightdeck setup-code` if you lose the code). Missed dependencies can always be installed later from the Server page.

Prefer the terminal? Run `sudo flightdeck` interactively and the setup wizard runs there instead. Automating with cloud-init or Ansible? Set `FLIGHTDECK_ADMIN_USER` and `FLIGHTDECK_ADMIN_PASSWORD` in the service environment and setup is fully headless.

**Requirements:** a Linux VPS (amd64 or arm64), ports 80/443 open for apps and SSL, port 3000 for the dashboard (or put it behind a domain on the Server page).

### Uninstall

```bash
curl -sSL https://raw.githubusercontent.com/sahithvibudhi/flightdeck/main/scripts/uninstall.sh | sudo bash
```

Your data in `/var/flightdeck` is kept unless you pass `--purge`, and running apps and Caddy are not stopped.

## Command line

Everything common works from the server's shell too, which also suits agents that only have SSH:

```bash
sudo flightdeck status           # what is running and what is wrong; exits 1 on problems (--json for scripts)
sudo flightdeck deploy https://github.com/you/your-app
sudo flightdeck deploy your-app  # pull, build, restart
sudo flightdeck logs your-app
sudo flightdeck connect          # print the command that connects a coding agent
sudo flightdeck upgrade          # install the latest release, verify its checksum, restart; apps keep running
flightdeck upgrade --check       # just report whether a newer release exists
sudo flightdeck setup-code       # print the one-time code for browser setup
sudo flightdeck reset-password   # locked out? set a new admin password
flightdeck version
```

Domains, variables, and rollbacks are in the dashboard, the [API](docs/API.md), and [MCP](docs/MCP.md) for coding agents.

## Deploying an app

Press **New app** and paste a repository URL. Flightdeck reads the code, shows the commands it will use, and you press **Put it online**. If the repository is private, it asks for a GitHub token right there. If the server lacks the runtime, it installs it first.

A `Procfile` with a `web:` line overrides the detected start command. Web apps must listen on the `PORT` environment variable.

Set a health check path to switch versions with zero downtime. Without one, there is a short gap between stopping the old process and starting the new one; the build itself never causes downtime.

To deploy on every push, copy the webhook URL from the app's Settings tab into your GitHub repo's webhook settings.

## Docs

- [Architecture](docs/ARCHITECTURE.md): how the single binary, Caddy, SQLite, and app processes fit together
- [API reference](docs/API.md): every endpoint, including webhooks and the SSE log stream
- [MCP](docs/MCP.md): connect Claude Code, Cursor, or any MCP client
- [Roadmap](docs/ROADMAP.md): what's next and what's deliberately out of scope
- [Research](docs/RESEARCH.md): the competitive analysis behind flightdeck's positioning
- [Contributing](CONTRIBUTING.md): conventions, project structure, and the OrbStack workflow
- [Security policy](SECURITY.md): threat model and how to report vulnerabilities

## Tech stack

| Component | Choice |
|---|---|
| Language | Go |
| UI | React + TypeScript (Vite), embedded via go:embed |
| Database | SQLite (modernc.org/sqlite, pure Go) |
| Reverse proxy | Caddy (subprocess, auto SSL) |
| Router | chi |
| Auth | bcrypt + JWT, per-IP login rate limiting |
| Process management | os/exec, process groups, PID adoption |

## Roadmap

Postgres/Redis provisioning with scheduled backups and cron jobs are next. See [docs/ROADMAP.md](docs/ROADMAP.md) for the full plan.

## License

[MIT](LICENSE)
