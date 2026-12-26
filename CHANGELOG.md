# Changelog

## [0.3.0] - 2026-12-26

**Upgrading from 0.2.0 or older:** run the install script again once instead of `flightdeck upgrade`. It updates the systemd unit, and without that the apps-stay-up fix below does not apply. Your data is kept.

### Added
- Paste a repository, folder, or zip and flightdeck suggests the build and start commands (`POST /api/detect`). It also finds the default branch, asks for a GitHub token when a repository is private, and installs a missing runtime.
- A warning when a running app isn't listening on its port.
- Every app gets a working `http://<name>.<ip>.sslip.io` address.
- `flightdeck static [dir]` serves static sites, without exposing dotfiles.
- The installer prints a setup link that contains the setup code.
- The app page follows each deploy live and ends on the address, or the reason it failed.
- Upload a new version of a zip app.
- `flightdeck status`, `deploy`, `logs`, and `connect` on the command line.
- flightdeck is an MCP server at `/mcp`, so Claude Code, Cursor, and other agents can run it. API tokens limit what they may do.
- Agents can put a repo online with one `create_app` call, and ask `check_health` what is wrong. `update_app` fixes a wrong command.
- When an app crashes, the dashboard, `check_health`, and `flightdeck status` say what its log says, which variable is missing, and which version last worked.
- An hour of CPU and memory history for each app.
- Deploys started by an API token carry the token's name.
- `flightdeck upgrade`, `setup-code`, `reset-password`, and `version`.

### Changed
- New dashboard. Each app is a window onto its real page, the horizon is the server's last hour, and the sky turns red when visitors can't reach an app.
- MCP `create_app` now also deploys; `start_command` is optional.
- Setup asks for a password only. Settings is now two pages, Agents and Server.
- Deploys build before stopping the old process. A deploy fails if the app exits right after starting.
- Webhooks deploy only for pushes to the app's branch.
- flightdeck no longer writes a `.env` file into the app's directory. Variables are passed to the process. Apps that read `.env` themselves should use the environment.

### Fixed
- An app fixed by setting a variable after a failed deploy kept showing as failed, with the wrong version marked live.
- An app's CPU was its average since it started, not what it uses now.
- Stopping, crashing, or upgrading flightdeck under systemd killed every app and Caddy.
- A deploy from a server folder overwrote the folder's own `.env`.
- Changing an app's branch or repository had no effect on the next deploy.
- A failed build took the app down, on a deploy or a restart.
- Caddy is restarted if it dies.
- Creating apps at the same time could fail with a port conflict, and ports used by other programs were handed out.
- An app could show as stopped right after a deploy while it was running.
- The database, which holds secrets, was readable by every user on the server.
- An address with no app behind it returned a blank 200; it is now a 404.
- Installing Go gets the current release instead of 1.23.4.
- The header overflowed on phones.

## [0.1.0] - 2026-07-14

First versioned release.

### Added
- Browser-based first-run setup at `/setup`. Works under systemd with no terminal. Headless setup via `FLIGHTDECK_ADMIN_USER` and `FLIGHTDECK_ADMIN_PASSWORD`.
- Push-to-deploy webhooks per app (`POST /hooks/{id}`), GitHub signature compatible.
- Deployment history with trigger, status, and commit info.
- Live log streaming over SSE. Log files capped at 5MB.
- Crash auto-restart with backoff. Repeated failures mark the app crashed.
- Zero-downtime deploys for apps with a health check path.
- Process adoption: flightdeck restarts and upgrades do not touch running apps.
- Deploys from a server path (`work_dir`).
- Caddy and git installable from Settings. Installing Caddy starts the proxy and registers routes without a restart.
- Caddy download falls back to GitHub releases.
- One-click sample app on the empty dashboard.
- App URLs on cards, detail page, and the deploy success screen. Server IP in `/api/system`.
- Warning banner when Caddy is not running.
- Login rate limiting.
- Env var name validation. Domain validation and normalization.
- Toasts, confirm dialogs, light theme, status colors, a11y fixes.
- CI and release automation. Install script with checksum verification.
- LICENSE, CONTRIBUTING, SECURITY, issue and PR templates.

### Fixed
- Install script pointed at a broken release URL.
- Port edits now update Caddy routes and restart the process.
- Start commands run through a shell in their own process group.
- Reboots no longer re-run build commands.
- Settings token replace button.
- Git tokens no longer leak into process lists or error output.
- Deploys for the same app no longer run concurrently.
- Delete while running no longer fails on a busy database.
