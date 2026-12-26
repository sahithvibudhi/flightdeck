# MCP: let your coding agent run your server

flightdeck is an MCP server. Claude Code, Cursor, or any client that speaks MCP over HTTP can list your apps, read logs, deploy, roll back, and debug, using the same permissions as an API token.

The endpoint is `/mcp` on your panel, for example `https://panel.example.com/mcp` or `http://<server-ip>:3000/mcp`.

## Connect

The easy way: open **Settings → Agents & tokens**, pick a scope, click **Create token**, and copy the command it shows. Or run `sudo flightdeck connect` on the server; add `read` or `admin` for another scope.

By hand, with a token from the same page:

```bash
claude mcp add --transport http flightdeck https://panel.example.com/mcp \
  --header "Authorization: Bearer fd_..."
```

For clients configured with JSON (Cursor's `mcp.json` and similar):

```json
{
  "mcpServers": {
    "flightdeck": {
      "url": "https://panel.example.com/mcp",
      "headers": { "Authorization": "Bearer fd_..." }
    }
  }
}
```

Check it with `claude mcp list`; flightdeck should show as connected.

## Scopes

| Scope | Can do |
|---|---|
| `read` | look at everything: apps, logs, deployments, env var names, server status |
| `deploy` | the above, plus deploy, roll back, start, stop, restart |
| `admin` | the above, plus create apps, add and remove domains, set env vars, change settings |

No scope can create or delete tokens; that stays with the dashboard login. Start with `deploy` and only hand out `admin` when you want the agent to set things up.

## Tools

| Tool | Scope | What it does |
|---|---|---|
| `check_health` | read | what is wrong, if anything, plus every app with its address and usage; the place to start |
| `list_apps` | read | every app with status, port, domains, CPU, memory, last deploy, port check |
| `get_app` | read | one app in full; `port_check: "mismatch"` means it listens on the wrong port |
| `get_app_logs` | read | tail of stdout and stderr |
| `list_deployments` | read | recent deploys with status, commit, and failure detail |
| `get_deployment_log` | read | the full log of one deploy |
| `list_env_vars` | read | variable names only, never values |
| `get_server_status` | read | CPU, memory, disk, runtimes, Caddy, public IP |
| `deploy_app` | deploy | pull, build, restart; waits and returns the result and log tail |
| `rollback_deployment` | deploy | redeploy a previous commit; waits for the result |
| `start_app`, `stop_app`, `restart_app` | deploy | process control |
| `create_app` | admin | puts a git repo or server directory online: detects the commands, installs a missing runtime, deploys, returns the address |
| `update_app` | admin | change the start or build command, branch, or health check |
| `add_domain`, `remove_domain` | admin | serve an app on a domain with automatic SSL |
| `set_env_vars` | admin | add, change, or remove variables, keeping the rest |

Apps can be referred to by name. Webhook secrets and env var values are never returned, so transcripts are safe to share.

## Things to try

- "What's running on my server and is anything unhealthy?"
- "Deploy the api app and tell me if it worked."
- "The blog is returning 502, figure out why."
- "Put github.com/me/site online at site.example.com."

## Security notes

- Use HTTPS. Set a panel domain in Settings so the token is not sent in plain text. The Settings card warns when it is.
- Tokens don't expire. Revoke one in Settings and it stops working on the next request.
- Every tool call goes through the same auth and scope checks as the REST API.
