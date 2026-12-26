package api

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/sahithvibudhi/flightdeck/internal/auth"
	"github.com/sahithvibudhi/flightdeck/internal/db"
)

/*
The MCP server lets coding agents (Claude Code, Cursor, anything that
speaks MCP over HTTP) manage this server directly. It lives at /mcp on
the same listener as the dashboard and takes the same bearer
credentials as the REST API: an API token from the Agents page or a login JWT.

Every tool is a thin wrapper that replays a request against the REST
router with the caller's own Authorization header. Scope checks,
validation, and secret masking therefore stay in exactly one place,
and a read token can no more deploy through MCP than through curl.
*/

const mcpInstructions = `flightdeck runs apps as plain processes on this server, with Caddy in front for domains and automatic SSL.

Apps must listen on the port in the PORT environment variable. Refer to apps by name or id.

To put code online, call create_app with a repo_url. It works out how to build and run the code, installs what is missing, deploys, and returns the address. Then add_domain if the user has one.

To check on things, start with check_health. It lists what is wrong, if anything. For a failed deploy, read get_deployment_log; for a crash, get_app_logs. Fix a wrong command with update_app, then deploy_app. Environment changes need restart_app.`

// mcpDeployTimeout bounds how long deploy_app and rollback_deployment
// wait for the deploy to finish before returning what they have.
var mcpDeployTimeout = 10 * time.Minute

type mcpTools struct {
	router http.Handler
}

func newMCPHandler(database *sql.DB, router http.Handler) http.Handler {
	t := &mcpTools{router: router}
	server := mcp.NewServer(&mcp.Implementation{Name: "flightdeck", Version: Version}, &mcp.ServerOptions{
		Instructions: mcpInstructions,
	})
	t.register(server)

	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, &mcp.StreamableHTTPOptions{
		Stateless:    true,
		JSONResponse: true,
		// The SDK rejects loopback connections carrying a non-loopback Host
		// to stop DNS rebinding. Behind Caddy every request looks like that
		// (Caddy dials localhost:3000 with Host: panel.example.com), and
		// rebinding can't forge the bearer token this endpoint requires.
		DisableLocalhostProtection: true,
	})
	return mcpAuth(database, handler)
}

/*
mcpAuth admits any valid credential: a scoped API token or the admin
JWT. What the credential may do is decided per tool call, when the
replayed REST request passes through DBAuthMiddleware.
*/
func mcpAuth(database *sql.DB, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if token == "" || token == r.Header.Get("Authorization") {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "send Authorization: Bearer <token>; create one on the Agents page"})
			return
		}
		cfg, err := db.GetConfig(database)
		if err != nil {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "setup required"})
			return
		}
		if strings.HasPrefix(token, "fd_") {
			if _, err := db.GetAPITokenByHash(database, HashAPIToken(token)); err != nil {
				writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid or revoked token"})
				return
			}
		} else if _, err := auth.VerifyToken(token, cfg.JWTSecret); err != nil {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid or expired token"})
			return
		}
		// Tools only see headers; the host is how the caller reaches this
		// server, which app addresses are built from.
		r.Header.Set(hostHeader, r.Host)
		next.ServeHTTP(w, r)
	})
}

const hostHeader = "X-Flightdeck-Host"

// apiError is a REST failure surfaced to the agent as a tool error.
type apiError struct {
	status int
	msg    string
}

func (e *apiError) Error() string {
	if e.status == http.StatusForbidden {
		return "This token's scope does not allow that action. Create a deploy or admin token on the Agents page."
	}
	return e.msg
}

// call replays a REST request with the MCP caller's credentials.
func (t *mcpTools) call(ctx context.Context, req *mcp.CallToolRequest, method, path string, body any) ([]byte, error) {
	var rd *bytes.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		rd = bytes.NewReader(b)
	} else {
		rd = bytes.NewReader(nil)
	}

	// Drop chi's routing state from the outer /mcp request; chi reuses a
	// route context it finds, which would route the replay as the outer
	// request.
	ctx = context.WithValue(ctx, chi.RouteCtxKey, nil)
	r, err := http.NewRequestWithContext(ctx, method, path, rd)
	if err != nil {
		return nil, err
	}
	r.Header.Set("Content-Type", "application/json")
	if req != nil && req.Extra != nil && req.Extra.Header != nil {
		r.Header.Set("Authorization", req.Extra.Header.Get("Authorization"))
		r.Host = req.Extra.Header.Get(hostHeader)
	}
	r.RemoteAddr = "127.0.0.1:0"

	rec := httptest.NewRecorder()
	t.router.ServeHTTP(rec, r)

	out := rec.Body.Bytes()
	if rec.Code >= 400 {
		var e struct {
			Error string `json:"error"`
		}
		msg := strings.TrimSpace(string(out))
		if json.Unmarshal(out, &e) == nil && e.Error != "" {
			msg = e.Error
		}
		return nil, &apiError{status: rec.Code, msg: msg}
	}
	return out, nil
}

// resolveApp accepts an app name or id and returns the id.
func (t *mcpTools) resolveApp(ctx context.Context, req *mcp.CallToolRequest, ref string) (string, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return "", errors.New("app is required (name or id)")
	}
	out, err := t.call(ctx, req, http.MethodGet, "/api/apps", nil)
	if err != nil {
		return "", err
	}
	var apps []struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	if err := json.Unmarshal(out, &apps); err != nil {
		return "", err
	}
	names := make([]string, 0, len(apps))
	for _, a := range apps {
		if a.ID == ref || a.Name == ref {
			return a.ID, nil
		}
		names = append(names, a.Name)
	}
	sort.Strings(names)
	return "", fmt.Errorf("no app named %q. Apps on this server: %s", ref, strings.Join(names, ", "))
}

func textResult(v any) (*mcp.CallToolResult, any, error) {
	var text string
	switch x := v.(type) {
	case string:
		text = x
	case []byte:
		text = string(x)
	default:
		b, err := json.MarshalIndent(x, "", "  ")
		if err != nil {
			return nil, nil, err
		}
		text = string(b)
	}
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: text}}}, nil, nil
}

func errResult(err error) (*mcp.CallToolResult, any, error) {
	return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: err.Error()}}}, nil, nil
}

// stripSecrets removes the webhook secret from app JSON; agents don't
// need it and transcripts get shared.
func stripSecrets(raw []byte) any {
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return string(raw)
	}
	switch x := v.(type) {
	case map[string]any:
		delete(x, "webhook_secret")
	case []any:
		for _, item := range x {
			if m, ok := item.(map[string]any); ok {
				delete(m, "webhook_secret")
			}
		}
	}
	return v
}

type appArg struct {
	App string `json:"app" jsonschema:"app name or id"`
}

type logsArgs struct {
	App   string `json:"app" jsonschema:"app name or id"`
	Lines int    `json:"lines,omitempty" jsonschema:"number of log lines from the end, default 100, max 1000"`
}

type deploymentsArgs struct {
	App   string `json:"app" jsonschema:"app name or id"`
	Limit int    `json:"limit,omitempty" jsonschema:"most recent deployments to return, default 10"`
}

type deploymentLogArgs struct {
	App          string `json:"app" jsonschema:"app name or id"`
	DeploymentID string `json:"deployment_id" jsonschema:"id from list_deployments"`
}

type deployArgs struct {
	App        string `json:"app" jsonschema:"app name or id"`
	Background bool   `json:"background,omitempty" jsonschema:"return right away instead of waiting for the deploy to finish"`
}

type rollbackArgs struct {
	App          string `json:"app" jsonschema:"app name or id"`
	DeploymentID string `json:"deployment_id" jsonschema:"a previous successful deployment from list_deployments"`
	Background   bool   `json:"background,omitempty" jsonschema:"return right away instead of waiting for the rollback to finish"`
}

type updateAppArgs struct {
	App          string  `json:"app" jsonschema:"app name or id"`
	StartCommand string  `json:"start_command,omitempty"`
	BuildCommand *string `json:"build_command,omitempty" jsonschema:"empty string removes it"`
	Branch       string  `json:"branch,omitempty"`
	HealthPath   *string `json:"health_path,omitempty" jsonschema:"empty string removes it"`
}

type domainArgs struct {
	App    string `json:"app" jsonschema:"app name or id"`
	Domain string `json:"domain" jsonschema:"e.g. app.example.com; its DNS A record must point at this server"`
}

type setEnvArgs struct {
	App   string            `json:"app" jsonschema:"app name or id"`
	Set   map[string]string `json:"set,omitempty" jsonschema:"variables to add or overwrite"`
	Unset []string          `json:"unset,omitempty" jsonschema:"variable names to remove"`
}

type noArgs struct{}

func (t *mcpTools) register(s *mcp.Server) {
	readOnly := &mcp.ToolAnnotations{ReadOnlyHint: true}

	mcp.AddTool(s, &mcp.Tool{Name: "check_health", Description: "Is everything OK? Lists problems (crashes with their reason and a version to roll back to, failed deploys, wrong ports, full disk) and every app with its address and usage. Start here when monitoring.", Annotations: readOnly},
		func(ctx context.Context, req *mcp.CallToolRequest, _ noArgs) (*mcp.CallToolResult, any, error) {
			out, err := t.call(ctx, req, http.MethodGet, "/api/status", nil)
			if err != nil {
				return errResult(err)
			}
			return textResult(out)
		})

	mcp.AddTool(s, &mcp.Tool{Name: "list_apps", Description: "List every app with status, port, domains, CPU and memory, last deploy, and port_check.", Annotations: readOnly},
		func(ctx context.Context, req *mcp.CallToolRequest, _ noArgs) (*mcp.CallToolResult, any, error) {
			out, err := t.call(ctx, req, http.MethodGet, "/api/apps", nil)
			if err != nil {
				return errResult(err)
			}
			return textResult(stripSecrets(out))
		})

	mcp.AddTool(s, &mcp.Tool{Name: "get_app", Description: "Full detail for one app: config, status, domains, metrics, last deploy, and port_check (\"mismatch\" means it listens on listening_ports instead of its assigned port).", Annotations: readOnly},
		func(ctx context.Context, req *mcp.CallToolRequest, in appArg) (*mcp.CallToolResult, any, error) {
			id, err := t.resolveApp(ctx, req, in.App)
			if err != nil {
				return errResult(err)
			}
			out, err := t.call(ctx, req, http.MethodGet, "/api/apps/"+id, nil)
			if err != nil {
				return errResult(err)
			}
			return textResult(stripSecrets(out))
		})

	mcp.AddTool(s, &mcp.Tool{Name: "get_app_logs", Description: "Tail an app's stdout and stderr, including build output and crash restarts.", Annotations: readOnly},
		func(ctx context.Context, req *mcp.CallToolRequest, in logsArgs) (*mcp.CallToolResult, any, error) {
			id, err := t.resolveApp(ctx, req, in.App)
			if err != nil {
				return errResult(err)
			}
			n := in.Lines
			if n <= 0 {
				n = 100
			}
			if n > 1000 {
				n = 1000
			}
			out, err := t.call(ctx, req, http.MethodGet, fmt.Sprintf("/api/apps/%s/logs?lines=%d", id, n), nil)
			if err != nil {
				return errResult(err)
			}
			var resp struct {
				Lines []string `json:"lines"`
			}
			json.Unmarshal(out, &resp)
			if len(resp.Lines) == 0 {
				return textResult("(log is empty)")
			}
			return textResult(strings.Join(resp.Lines, "\n"))
		})

	mcp.AddTool(s, &mcp.Tool{Name: "list_deployments", Description: "Recent deployments for an app, newest first, with status, trigger, commit, and failure detail.", Annotations: readOnly},
		func(ctx context.Context, req *mcp.CallToolRequest, in deploymentsArgs) (*mcp.CallToolResult, any, error) {
			id, err := t.resolveApp(ctx, req, in.App)
			if err != nil {
				return errResult(err)
			}
			out, err := t.call(ctx, req, http.MethodGet, "/api/apps/"+id+"/deployments", nil)
			if err != nil {
				return errResult(err)
			}
			var deps []any
			if json.Unmarshal(out, &deps) != nil {
				return textResult(out)
			}
			limit := in.Limit
			if limit <= 0 {
				limit = 10
			}
			if len(deps) > limit {
				deps = deps[:limit]
			}
			return textResult(deps)
		})

	mcp.AddTool(s, &mcp.Tool{Name: "get_deployment_log", Description: "The captured log of one deployment: git pull, build output, health check, and traffic switch.", Annotations: readOnly},
		func(ctx context.Context, req *mcp.CallToolRequest, in deploymentLogArgs) (*mcp.CallToolResult, any, error) {
			id, err := t.resolveApp(ctx, req, in.App)
			if err != nil {
				return errResult(err)
			}
			lines, running, err := t.deploymentLog(ctx, req, id, in.DeploymentID)
			if err != nil {
				return errResult(err)
			}
			text := strings.Join(lines, "\n")
			if running {
				text += "\n(deploy still running)"
			}
			return textResult(text)
		})

	mcp.AddTool(s, &mcp.Tool{Name: "get_server_status", Description: "Server health: CPU, memory, disk, installed runtimes, Caddy status, and the public IP.", Annotations: readOnly},
		func(ctx context.Context, req *mcp.CallToolRequest, _ noArgs) (*mcp.CallToolResult, any, error) {
			info, err := t.call(ctx, req, http.MethodGet, "/api/system", nil)
			if err != nil {
				return errResult(err)
			}
			resp := map[string]any{"system": json.RawMessage(info)}
			if hist, err := t.call(ctx, req, http.MethodGet, "/api/system/metrics", nil); err == nil {
				var h struct {
					Snapshots []json.RawMessage `json:"snapshots"`
				}
				if json.Unmarshal(hist, &h) == nil && len(h.Snapshots) > 0 {
					resp["latest_metrics"] = h.Snapshots[len(h.Snapshots)-1]
				}
			}
			return textResult(resp)
		})

	mcp.AddTool(s, &mcp.Tool{Name: "deploy_app", Description: "Pull the latest code, build, and restart (zero-downtime when the app has a health_path). Waits for the result and returns the status and the end of the deploy log. Needs a deploy or admin token."},
		func(ctx context.Context, req *mcp.CallToolRequest, in deployArgs) (*mcp.CallToolResult, any, error) {
			id, err := t.resolveApp(ctx, req, in.App)
			if err != nil {
				return errResult(err)
			}
			out, err := t.call(ctx, req, http.MethodPost, "/api/apps/"+id+"/deploy", nil)
			if err != nil {
				return errResult(err)
			}
			return t.finishDeploy(ctx, req, id, out, in.Background)
		})

	mcp.AddTool(s, &mcp.Tool{Name: "rollback_deployment", Description: "Redeploy the commit of a previous successful deployment. Waits for the result. Needs a deploy or admin token."},
		func(ctx context.Context, req *mcp.CallToolRequest, in rollbackArgs) (*mcp.CallToolResult, any, error) {
			id, err := t.resolveApp(ctx, req, in.App)
			if err != nil {
				return errResult(err)
			}
			out, err := t.call(ctx, req, http.MethodPost, "/api/apps/"+id+"/deployments/"+url.PathEscape(in.DeploymentID)+"/rollback", nil)
			if err != nil {
				return errResult(err)
			}
			return t.finishDeploy(ctx, req, id, out, in.Background)
		})

	for _, action := range []struct{ name, verb, desc string }{
		{"start_app", "start", "Start a stopped or crashed app (runs its build command first)."},
		{"stop_app", "stop", "Stop an app."},
		{"restart_app", "restart", "Restart an app, for example to pick up environment changes."},
	} {
		verb := action.verb
		mcp.AddTool(s, &mcp.Tool{Name: action.name, Description: action.desc + " Needs a deploy or admin token."},
			func(ctx context.Context, req *mcp.CallToolRequest, in appArg) (*mcp.CallToolResult, any, error) {
				id, err := t.resolveApp(ctx, req, in.App)
				if err != nil {
					return errResult(err)
				}
				out, err := t.call(ctx, req, http.MethodPost, "/api/apps/"+id+"/"+verb, nil)
				if err != nil {
					return errResult(err)
				}
				return textResult(out)
			})
	}

	mcp.AddTool(s, &mcp.Tool{Name: "create_app", Description: "Put a git repo (or a folder on the server) online: detects how to run it, installs a missing runtime, builds, deploys, and returns the address. Waits for the result. Needs an admin token."},
		func(ctx context.Context, req *mcp.CallToolRequest, in NewApp) (*mcp.CallToolResult, any, error) {
			id, started, err := CreateAndDeploy(func(method, path string, body any) ([]byte, error) {
				return t.call(ctx, req, method, path, body)
			}, in, func(string) {})
			if err != nil {
				return errResult(err)
			}
			return t.finishDeploy(ctx, req, id, started, false)
		})

	mcp.AddTool(s, &mcp.Tool{Name: "update_app", Description: "Change how an app runs. Omitted fields keep their value. Call deploy_app afterwards to apply. Needs an admin token."},
		func(ctx context.Context, req *mcp.CallToolRequest, in updateAppArgs) (*mcp.CallToolResult, any, error) {
			id, err := t.resolveApp(ctx, req, in.App)
			if err != nil {
				return errResult(err)
			}
			in.App = ""
			out, err := t.call(ctx, req, http.MethodPut, "/api/apps/"+id, in)
			if err != nil {
				return errResult(err)
			}
			return textResult(stripSecrets(out))
		})

	mcp.AddTool(s, &mcp.Tool{Name: "add_domain", Description: "Serve an app on a domain with automatic SSL. Point the domain's DNS A record at the server IP (see get_server_status) first. Needs an admin token."},
		func(ctx context.Context, req *mcp.CallToolRequest, in domainArgs) (*mcp.CallToolResult, any, error) {
			id, err := t.resolveApp(ctx, req, in.App)
			if err != nil {
				return errResult(err)
			}
			out, err := t.call(ctx, req, http.MethodPost, "/api/apps/"+id+"/domains", map[string]string{"domain": in.Domain})
			if err != nil {
				return errResult(err)
			}
			return textResult(out)
		})

	mcp.AddTool(s, &mcp.Tool{Name: "remove_domain", Description: "Stop serving an app on a domain. Needs an admin token.", Annotations: &mcp.ToolAnnotations{DestructiveHint: ptr(true)}},
		func(ctx context.Context, req *mcp.CallToolRequest, in domainArgs) (*mcp.CallToolResult, any, error) {
			id, err := t.resolveApp(ctx, req, in.App)
			if err != nil {
				return errResult(err)
			}
			out, err := t.call(ctx, req, http.MethodDelete, "/api/apps/"+id+"/domains/"+url.PathEscape(strings.ToLower(strings.TrimSpace(in.Domain))), nil)
			if err != nil {
				return errResult(err)
			}
			return textResult(out)
		})

	mcp.AddTool(s, &mcp.Tool{Name: "list_env_vars", Description: "Names of an app's environment variables. Values are not returned.", Annotations: readOnly},
		func(ctx context.Context, req *mcp.CallToolRequest, in appArg) (*mcp.CallToolResult, any, error) {
			id, err := t.resolveApp(ctx, req, in.App)
			if err != nil {
				return errResult(err)
			}
			vars, err := t.envs(ctx, req, id)
			if err != nil {
				return errResult(err)
			}
			keys := make([]string, 0, len(vars))
			for _, v := range vars {
				keys = append(keys, v.Key)
			}
			return textResult(map[string]any{"keys": keys})
		})

	mcp.AddTool(s, &mcp.Tool{Name: "set_env_vars", Description: "Add, overwrite, or remove an app's environment variables; others are kept. Call restart_app afterwards to apply. Needs an admin token."},
		func(ctx context.Context, req *mcp.CallToolRequest, in setEnvArgs) (*mcp.CallToolResult, any, error) {
			id, err := t.resolveApp(ctx, req, in.App)
			if err != nil {
				return errResult(err)
			}
			vars, err := t.envs(ctx, req, id)
			if err != nil {
				return errResult(err)
			}
			remove := map[string]bool{}
			for _, k := range in.Unset {
				remove[k] = true
			}
			merged := []envPair{}
			for _, v := range vars {
				if _, overwritten := in.Set[v.Key]; overwritten || remove[v.Key] {
					continue
				}
				merged = append(merged, v)
			}
			keys := make([]string, 0, len(in.Set))
			for k := range in.Set {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				merged = append(merged, envPair{Key: k, Value: in.Set[k]})
			}
			if _, err := t.call(ctx, req, http.MethodPut, "/api/apps/"+id+"/envs", merged); err != nil {
				return errResult(err)
			}
			names := make([]string, 0, len(merged))
			for _, v := range merged {
				names = append(names, v.Key)
			}
			return textResult(map[string]any{"keys": names, "note": "saved; restart_app to apply to the running process"})
		})
}

func ptr[T any](v T) *T { return &v }

type envPair struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

func (t *mcpTools) envs(ctx context.Context, req *mcp.CallToolRequest, appID string) ([]envPair, error) {
	out, err := t.call(ctx, req, http.MethodGet, "/api/apps/"+appID+"/envs", nil)
	if err != nil {
		return nil, err
	}
	var vars []envPair
	if err := json.Unmarshal(out, &vars); err != nil {
		return nil, err
	}
	return vars, nil
}

func (t *mcpTools) deploymentLog(ctx context.Context, req *mcp.CallToolRequest, appID, depID string) ([]string, bool, error) {
	out, err := t.call(ctx, req, http.MethodGet, "/api/apps/"+appID+"/deployments/"+url.PathEscape(depID)+"/logs", nil)
	if err != nil {
		return nil, false, err
	}
	var resp struct {
		Lines   []string `json:"lines"`
		Running bool     `json:"running"`
	}
	if err := json.Unmarshal(out, &resp); err != nil {
		return nil, false, err
	}
	return resp.Lines, resp.Running, nil
}

/*
finishDeploy waits for a started deploy to finish (unless background)
and reports its outcome with the tail of its log, so an agent learns
whether the deploy worked from one tool call.
*/
func (t *mcpTools) finishDeploy(ctx context.Context, req *mcp.CallToolRequest, appID string, started []byte, background bool) (*mcp.CallToolResult, any, error) {
	var resp struct {
		DeploymentID string `json:"deployment_id"`
		Message      string `json:"message"`
	}
	json.Unmarshal(started, &resp)
	if resp.DeploymentID == "" {
		// Coalesced into a deploy that is already running.
		return textResult(map[string]string{"message": resp.Message})
	}
	if background {
		return textResult(map[string]string{"deployment_id": resp.DeploymentID, "status": "running"})
	}

	ctx, cancel := context.WithTimeout(ctx, mcpDeployTimeout)
	defer cancel()
	var lines []string
	for {
		l, running, err := t.deploymentLog(ctx, req, appID, resp.DeploymentID)
		if err != nil && ctx.Err() == nil {
			return errResult(err)
		}
		lines = l
		if !running || ctx.Err() != nil {
			break
		}
		select {
		case <-ctx.Done():
		case <-time.After(time.Second):
		}
	}

	result := map[string]any{"deployment_id": resp.DeploymentID, "status": "running"}
	if out, err := t.call(context.Background(), req, http.MethodGet, "/api/apps/"+appID+"/deployments", nil); err == nil {
		var deps []map[string]any
		json.Unmarshal(out, &deps)
		for _, d := range deps {
			if d["id"] == resp.DeploymentID {
				result["status"] = d["status"]
				if detail, _ := d["detail"].(string); detail != "" {
					result["detail"] = detail
				}
				if sha, _ := d["commit_sha"].(string); sha != "" {
					result["commit"] = sha
				}
				break
			}
		}
	}
	if result["status"] == "success" {
		if url := t.appURL(req, appID); url != "" {
			result["url"] = url
		}
	}
	if len(lines) > 40 {
		lines = lines[len(lines)-40:]
	}
	result["log_tail"] = strings.Join(lines, "\n")

	if result["status"] == "failed" {
		result["next"] = "The app exists, so don't create it again. Fix the cause (update_app changes its commands, set_env_vars its variables), then call deploy_app."
		b, _ := json.MarshalIndent(result, "", "  ")
		return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: string(b)}}}, nil, nil
	}
	return textResult(result)
}

func (t *mcpTools) appURL(req *mcp.CallToolRequest, appID string) string {
	var app struct {
		Name string `json:"name"`
	}
	var st Status
	if out, err := t.call(context.Background(), req, http.MethodGet, "/api/apps/"+appID, nil); err != nil || json.Unmarshal(out, &app) != nil {
		return ""
	}
	if out, err := t.call(context.Background(), req, http.MethodGet, "/api/status", nil); err != nil || json.Unmarshal(out, &st) != nil {
		return ""
	}
	for _, a := range st.Apps {
		if a.Name == app.Name {
			return a.URL
		}
	}
	return ""
}
