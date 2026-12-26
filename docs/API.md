# API reference

All routes live under `/api`. Every route except login and first-run setup requires `Authorization: Bearer <token>`, where the token is either the login JWT or an API token from the Agents page.

API tokens start with `fd_` and carry a scope: `read` allows GET requests, `deploy` adds start, stop, restart, pull, deploy, and rollback, and `admin` allows everything except managing tokens. Coding agents can use the same tokens over [MCP](MCP.md).

## Setup and auth

```
GET    /api/setup/status            {needs_setup}
POST   /api/setup                   {setup_code, username, password, domain?} -> {token}
                                    (first run only; code is in <data dir>/setup-code)
POST   /api/auth/login              {username, password} -> {token}            (rate limited)
POST   /api/auth/password           {current, new}
```

## Apps

```
GET    /api/apps                    List all apps
POST   /api/detect                  Work out how to run some code: {repo_url, branch?}, {work_dir},
                                    or a multipart zip `file` -> {runtime, label, build_command,
                                    start_command, branch, runtime_ready}. A repo that can't be read
                                    returns 422 with needs_auth: true
POST   /api/apps                    Create {name, start_command, build_command?, port?, repo_url?, branch?, work_dir?, health_path?}
GET    /api/apps/:id                Get app detail
PUT    /api/apps/:id                Update config (port changes re-route domains and restart)
DELETE /api/apps/:id                Stop and remove app
POST   /api/apps/:id/upload         Upload zip to app directory
POST   /api/apps/:id/start          Start app
POST   /api/apps/:id/stop           Stop app
POST   /api/apps/:id/restart        Restart app
POST   /api/apps/:id/pull           Git pull latest changes
POST   /api/apps/:id/deploy         Pull + build + restart, recorded in history
GET    /api/apps/:id/metrics        CPU and memory over the last hour, every 30 seconds {samples}
GET    /api/apps/:id/face           What its home page is: {kind, embed, title, color, text, error_code}
GET    /api/apps/:id/deployments    Deployment history
GET    /api/deployments             Recent deployments across all apps
POST   /api/apps/:id/deployments/:depID/rollback     Roll back to that deployment's commit
GET    /api/apps/:id/deployments/:depID/logs         Captured deploy log {lines, running}
GET    /api/apps/:id/deployments/:depID/logs/stream  Live deploy log (SSE; ends with "done" event)
GET    /api/apps/:id/logs?lines=100 Log snapshot
GET    /api/apps/:id/logs/stream    Live log tail (SSE; pass ?token=)
POST   /api/apps/:id/webhook-secret Rotate the push-to-deploy secret
```

Running apps include `port_check` ("ok" or "mismatch") and `listening_ports`
in their responses: flightdeck reads /proc to verify the process group
actually listens on its assigned port, and the UI warns when it doesn't.

`cpu_percent` is measured over the last few seconds, as a share of one core.

A deployment's `triggered_by` is `manual`, `webhook`, `rollback`, or
`token:<name>` when an API token started it (`rollback:token:<name>` for a
rollback). `live` marks the deployment whose code the app runs.

## Push-to-deploy

```
POST   /hooks/:id                   GitHub-compatible webhook (X-Hub-Signature-256
                                    HMAC, or ?secret= for curl/CI)
```

Pushes deploy only when they are to the app's branch. Pings, other events, tags,
and deleted branches are acknowledged and ignored. A call without a GitHub
event header (curl, CI) always deploys.

## Environment variables, domains, settings

```
GET/PUT /api/apps/:id/envs          List / replace env vars [{key, value}]
GET/POST/DELETE /api/apps/:id/domains[/:name]
GET    /api/settings                Settings
PUT    /api/settings/domain         Panel domain
PUT    /api/settings/git-token      GitHub token
GET    /api/status                  {healthy, problems, apps, server}: is everything OK?
                                    A problem has {app, message, down} and, for a crash, `reason`
                                    (from the log), `missing_env`, and `last_good` when known
GET    /api/system                  Runtime detection, Caddy status, server IP
GET    /api/system/metrics          Server metrics history
POST   /api/system/install          Install a runtime (node, python, go, bun, deno, docker, caddy, git)
```
