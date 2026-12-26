# flightdeck

[![CI](https://github.com/sahithvibudhi/flightdeck/actions/workflows/ci.yml/badge.svg)](https://github.com/sahithvibudhi/flightdeck/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/sahithvibudhi/flightdeck)](https://github.com/sahithvibudhi/flightdeck/releases)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

**Paste a Git repository, get a running app on your own server.** Flightdeck is one small binary with a dashboard, a command line, and an MCP server for your coding agent. No Docker.

On a fresh Linux server:

```bash
curl -sSL https://raw.githubusercontent.com/sahithvibudhi/flightdeck/main/scripts/install.sh | sudo bash
```

Open the link it prints, choose a password, and paste a repository. Flightdeck works out how to build and run it, and gives it an address that works before you touch DNS.

![flightdeck demo: set a password, paste a repository, watch it build, see it live, then fix a crash](docs/screenshots/demo.webp)

## Why flightdeck?

**It leaves the server to your apps.** Flightdeck idles at about 16 MB of RAM. Caddy, the web server in front of your apps, adds 20 to 45 MB. There is no separate database, queue, or container runtime to feed.

**Your apps don't depend on it.** They are ordinary Linux processes. Stop, crash, or upgrade flightdeck and they keep serving; it picks them up again when it returns.

**It tells you what is wrong.** When an app goes down, the dashboard shows the line from its log that explains why, names the missing variable if that is the cause, and points to the last version that worked.

![an app that is down because a variable is missing, with a field to set it](docs/screenshots/crash.jpg)

## What it does

- **Reads your repo.** Detects Node, Next.js, Vite, Python (Django, FastAPI, Flask), Go, Bun, Deno, and static sites, fills in the commands, and installs a missing runtime. Zip uploads and folders already on the server work too.
- **Gives every app an address.** `http://<app>.<server-ip>.sslip.io` straight away, through the free [sslip.io](https://sslip.io) DNS service. Add your own domain and Caddy gets the certificate.
- **Deploys safely.** The build runs while the old version keeps serving, and a failed build changes nothing. Any earlier successful deploy is one click away.
- **Deploys on push.** Each app has a signed webhook for GitHub.
- **Switches without a gap.** With a health check path set, the new version has to answer before traffic moves to it. Without one, there is a short gap while the app restarts.
- **Restarts what crashes**, waiting longer each time, and tells you on Discord, Telegram, or any webhook.
- **Shows live logs, and an hour of CPU and memory** for the server and each app.

![home page with five apps](docs/screenshots/home.jpg)

Each app is a window onto its real page. The hills are the last hour of CPU, with a dot for every deploy. More screenshots: [new app](docs/screenshots/new-app.jpg), [app page](docs/screenshots/app.jpg), [light theme](docs/screenshots/home-light.jpg).

## Is it for you?

Yes, if you have a few apps, one server, and would rather not run a platform to run them.

Not yet, if you need any of these:

- **Isolation between apps.** Apps run as the same user as flightdeck, normally root, and share the server's one version of Node or Python. Only run code you trust. Read the [threat model](SECURITY.md).
- **Managed databases.** Postgres with backups is [next on the roadmap](docs/ROADMAP.md). Today you install your own, or use a hosted one.
- **Docker images, several servers, or a team.** There is one admin account.

| | flightdeck | Coolify | Dokploy | Kamal |
|---|---|---|---|---|
| Dashboard | Yes | Yes | Yes | No, command line |
| Apps run as | Linux processes | Docker containers | Docker containers | Docker containers |
| Plan for at least | 100 MB of RAM, plus your apps | [2 cores, 2 GB RAM](https://coolify.io/docs/get-started/installation) | [2 GB RAM](https://docs.dokploy.com/docs/core/installation) | Not stated |
| Deploys without a gap | With a health check | [Yes, with conditions](https://coolify.io/docs/applications/deployments/rolling-updates) | [With a health check](https://docs.dokploy.com/docs/core/applications/zero-downtime) | [Yes](https://kamal-deploy.org/docs/configuration/proxy/) |
| One-click databases and services | No | Yes | Yes | No |
| Several servers | No | Yes | Yes | Yes |

Checked against each project's own docs in December 2026. If one of the others fits better, use it; they are good.

## Let your AI do it

Paste this into Claude Code or any agent that can use a terminal:

```text
Install flightdeck on my server (ssh root@SERVER_IP) with
curl -sSL https://raw.githubusercontent.com/sahithvibudhi/flightdeck/main/scripts/install.sh | bash
Send me the setup link it prints and wait until I have chosen a password.
Then run "flightdeck connect admin" on the server, run the command it prints
here, and use it to put https://github.com/me/my-app online.
```

After that, ask in plain words: "is everything OK on my server?", "deploy the api", "why is the blog down?". You choose whether an agent may only look, deploy, or change everything. See [MCP](docs/MCP.md).

## Install notes

**You need** a Linux server with systemd (amd64 or arm64) and ports 80, 443, and 3000 open. Flightdeck and Caddy fit in under 100 MB of RAM, so size the server for your apps. Builds are usually the hungriest part: on a small server, add swap before building something like Next.js.

**The installer** downloads the binary, verifies its checksum, installs git and Caddy, and starts a systemd service. Nobody can claim the dashboard before you, because setup needs the one-time code in the link.

**Then add a domain for the dashboard** on the Server page. Until you do, it is served over plain HTTP on port 3000.

**To upgrade**, run `sudo flightdeck upgrade`. On 0.2.0 or older, run the installer again once instead. Apps keep running either way.

**Without a browser**, run `sudo flightdeck` for a setup wizard, or set `FLIGHTDECK_ADMIN_USER` and `FLIGHTDECK_ADMIN_PASSWORD` in the service environment.

**To uninstall:**

```bash
curl -sSL https://raw.githubusercontent.com/sahithvibudhi/flightdeck/main/scripts/uninstall.sh | sudo bash
```

This keeps your data in `/var/flightdeck` unless you pass `--purge`. Running apps and Caddy are left running, but nothing will start them again after a reboot.

## Command line

```bash
sudo flightdeck status           # what is running and what is wrong; exits 1 on problems
sudo flightdeck deploy https://github.com/you/your-app
sudo flightdeck deploy your-app  # pull, build, restart
sudo flightdeck logs your-app
sudo flightdeck connect          # print the command that connects a coding agent
sudo flightdeck upgrade
sudo flightdeck setup-code       # lost the setup link?
sudo flightdeck reset-password   # locked out?
```

## Preparing an app

Web apps must listen on the `PORT` environment variable. A `Procfile` with a `web:` line overrides the detected start command. For a private repository, flightdeck asks for a GitHub token when you add it. To deploy on push, copy the webhook URL from the app's Settings tab into the repository's webhook settings on GitHub.

## Docs

[Architecture](docs/ARCHITECTURE.md) · [API](docs/API.md) · [MCP](docs/MCP.md) · [Roadmap](docs/ROADMAP.md) · [Security](SECURITY.md) · [Contributing](CONTRIBUTING.md) · [Changelog](CHANGELOG.md)

Built with Go, SQLite, React, and [Caddy](https://caddyserver.com). [MIT](LICENSE) licensed.
