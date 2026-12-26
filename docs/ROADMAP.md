# Roadmap

Flightdeck's north star: **everything an indie dev needs to run a few apps on one cheap VPS, in one small binary**. Features that require a heavier platform (multi-server orchestration, teams at scale, 280 one-click services) are explicitly out of scope — use Coolify for that.

## Shipped (this cycle)

- CI + tag-triggered release automation; working one-command installer with checksum verification
- Browser-based first-run setup (systemd-friendly), headless setup via env vars
- Push-to-deploy webhooks (GitHub HMAC-compatible) + deployment history
- Live log streaming over SSE, log size caps
- Crash auto-restart with exponential backoff and a terminal `crashed` state
- Zero-downtime deploys via health checks and standby-port traffic switching
- Process adoption: flightdeck restarts/upgrades never touch running apps
- Working "Server Path" deploys (`work_dir`), config-edit reconciliation, shell-parsed start commands
- Git tokens out of URLs/process lists; login rate limiting
- Toasts, confirm dialogs, light theme, a11y pass, empty states
- Repo detection, built-in sslip.io addresses, build-before-swap deploys
- Rollback, notifications (Discord/Telegram/webhook), MCP server, `flightdeck upgrade`
- LICENSE, CONTRIBUTING, SECURITY, issue/PR templates, README with real measured numbers

## Next (rough order)

1. **Postgres provisioning + backups** — the top requested capability class. One-click install of Postgres (native package, not Docker), per-app database/user creation, `DATABASE_URL` injection, and `pg_dump` on a schedule with optional S3-compatible upload. Redis after.
2. **Cron jobs** — per-app scheduled commands with output capture and failure status; reuses the deployments-history UI pattern.
3. **Preview environments** — deploy a branch as `<app>-preview` on an auto-assigned port + subdomain from a PR webhook; delete on merge/close.
4. **Run as non-root** — dedicated `flightdeck` user with `CAP_NET_BIND_SERVICE` for Caddy, opt-in per-app users for isolation. Needs design for runtime installs.

## Marketing next steps

- A 30–60s GIF of install → deploy → push-to-deploy for the README hero
- "flightdeck vs Coolify vs Dokploy" honest comparison post (SEO: this is the highest-traffic query family in the niche)
- Show HN / r/selfhosted launch once Postgres provisioning ships (the most-asked question will be "does it do databases?")
- Measure and publish idle RAM/CPU on a real $5 VPS alongside Coolify/Dokploy on the same box

## Explicitly not planned

- Docker as a deployment target (use Dokploy/Coolify)
- Multi-server orchestration
- Teams/RBAC beyond a single admin (until there's real demand)
- A separate cloud/SaaS offering
