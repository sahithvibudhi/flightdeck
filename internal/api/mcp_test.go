package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/sahithvibudhi/flightdeck/internal/auth"
	dbpkg "github.com/sahithvibudhi/flightdeck/internal/db"
	"github.com/sahithvibudhi/flightdeck/internal/process"
	"github.com/sahithvibudhi/flightdeck/internal/testutil"
)

type bearerTransport struct{ token string }

func (b bearerTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+b.token)
	return http.DefaultTransport.RoundTrip(r)
}

// mcpServer runs the full router over real HTTP with one seeded app and
// a token per scope.
func mcpServer(t *testing.T) (*httptest.Server, map[string]string) {
	t.Helper()
	database := testutil.NewTestDB(t)
	seedTestConfig(t, database, "hash", "secret")
	seedTestApp(t, database, "blog", 4100)

	dir := t.TempDir()
	pm := process.NewManager(database, dir)
	pm.ListenTimeout = 100 * time.Millisecond
	t.Cleanup(func() {
		apps, _ := dbpkg.ListApps(database)
		for _, a := range apps {
			pm.StopApp(a.ID)
		}
	})
	srv := httptest.NewServer(NewRouter(database, pm, dir))
	t.Cleanup(srv.Close)

	tokens := map[string]string{}
	for _, scope := range []string{"read", "deploy", "admin"} {
		plain := "fd_test_" + scope
		if _, err := dbpkg.InsertAPIToken(database, scope, HashAPIToken(plain), scope); err != nil {
			t.Fatal(err)
		}
		tokens[scope] = plain
	}
	jwt, err := auth.IssueToken("admin", "secret")
	if err != nil {
		t.Fatal(err)
	}
	tokens["jwt"] = jwt
	return srv, tokens
}

func mcpConnect(t *testing.T, url, token string) *mcp.ClientSession {
	t.Helper()
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil)
	session, err := client.Connect(context.Background(), &mcp.StreamableClientTransport{
		Endpoint:   url + "/mcp",
		HTTPClient: &http.Client{Transport: bearerTransport{token}},
	}, nil)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { session.Close() })
	return session
}

func callTool(t *testing.T, s *mcp.ClientSession, name string, args map[string]any) (string, bool) {
	t.Helper()
	res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	var text strings.Builder
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			text.WriteString(tc.Text)
		}
	}
	return text.String(), res.IsError
}

func TestMCP_RejectsMissingAndBadCredentials(t *testing.T) {
	srv, _ := mcpServer(t)
	for _, auth := range []string{"", "Bearer fd_nope", "Bearer not-a-jwt"} {
		req, _ := http.NewRequest(http.MethodPost, srv.URL+"/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
		req.Header.Set("Content-Type", "application/json")
		if auth != "" {
			req.Header.Set("Authorization", auth)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("auth %q: expected 401, got %d", auth, resp.StatusCode)
		}
	}
}

func TestMCP_ListsToolsAndReadsApps(t *testing.T) {
	srv, tokens := mcpServer(t)
	s := mcpConnect(t, srv.URL, tokens["read"])

	tools, err := s.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, tool := range tools.Tools {
		names[tool.Name] = true
	}
	for _, want := range []string{"list_apps", "get_app", "get_app_logs", "deploy_app", "rollback_deployment", "create_app", "add_domain", "set_env_vars"} {
		if !names[want] {
			t.Errorf("missing tool %s", want)
		}
	}

	text, isErr := callTool(t, s, "list_apps", nil)
	if isErr || !strings.Contains(text, `"blog"`) {
		t.Fatalf("list_apps: err=%v %s", isErr, text)
	}

	// Apps resolve by name, and secrets never reach the transcript.
	text, isErr = callTool(t, s, "get_app", map[string]any{"app": "blog"})
	if isErr || !strings.Contains(text, `"port": 4100`) || strings.Contains(text, "webhook_secret") {
		t.Fatalf("get_app: err=%v %s", isErr, text)
	}

	text, isErr = callTool(t, s, "get_app", map[string]any{"app": "nope"})
	if !isErr || !strings.Contains(text, "blog") {
		t.Fatalf("unknown app should list real apps, got err=%v %s", isErr, text)
	}
}

func TestMCP_EnforcesTokenScope(t *testing.T) {
	srv, tokens := mcpServer(t)

	read := mcpConnect(t, srv.URL, tokens["read"])
	text, isErr := callTool(t, read, "stop_app", map[string]any{"app": "blog"})
	if !isErr || !strings.Contains(text, "scope") {
		t.Fatalf("read token must not stop apps, got err=%v %s", isErr, text)
	}

	deploy := mcpConnect(t, srv.URL, tokens["deploy"])
	if text, isErr := callTool(t, deploy, "stop_app", map[string]any{"app": "blog"}); isErr {
		t.Fatalf("deploy token should stop apps: %s", text)
	}
	text, isErr = callTool(t, deploy, "set_env_vars", map[string]any{"app": "blog", "set": map[string]string{"A": "1"}})
	if !isErr || !strings.Contains(text, "scope") {
		t.Fatalf("deploy token must not edit env vars, got err=%v %s", isErr, text)
	}
}

func TestMCP_AdminCanConfigure(t *testing.T) {
	srv, tokens := mcpServer(t)

	for _, cred := range []string{"admin", "jwt"} {
		s := mcpConnect(t, srv.URL, tokens[cred])
		name := "api-" + cred
		if text, isErr := callTool(t, s, "create_app", map[string]any{"name": name, "work_dir": t.TempDir(), "start_command": "exec sleep 60", "env": map[string]string{"A": "0"}}); isErr || !strings.Contains(text, `"success"`) {
			t.Fatalf("%s create_app should deploy: %s", cred, text)
		}

		if text, isErr := callTool(t, s, "set_env_vars", map[string]any{"app": name, "set": map[string]string{"B": "2", "A": "1"}}); isErr {
			t.Fatalf("%s set_env_vars: %s", cred, text)
		}
		if text, isErr := callTool(t, s, "set_env_vars", map[string]any{"app": name, "set": map[string]string{"C": "3"}, "unset": []string{"A"}}); isErr {
			t.Fatalf("%s set_env_vars merge: %s", cred, text)
		}
		text, isErr := callTool(t, s, "list_env_vars", map[string]any{"app": name})
		if isErr || !strings.Contains(text, `"B"`) || !strings.Contains(text, `"C"`) || strings.Contains(text, `"A"`) {
			t.Fatalf("%s env merge wrong: %s", cred, text)
		}
		if strings.Contains(text, `"2"`) || strings.Contains(text, `"3"`) {
			t.Fatalf("%s list_env_vars leaked values: %s", cred, text)
		}
	}
}

func TestTokenAllowed_Scopes(t *testing.T) {
	cases := []struct {
		scope, method, path string
		want                bool
	}{
		{"read", "GET", "/api/apps", true},
		{"read", "POST", "/api/apps/x/deploy", false},
		{"deploy", "POST", "/api/apps/x/deploy", true},
		{"deploy", "POST", "/api/apps/x/deployments/d1/rollback", true},
		{"deploy", "POST", "/api/apps", false},
		{"deploy", "GET", "/api/settings", false},
		{"admin", "POST", "/api/apps", true},
		{"admin", "PUT", "/api/settings/domain", true},
		{"admin", "POST", "/api/tokens", false},
		{"admin", "GET", "/api/tokens", false},
	}
	for _, c := range cases {
		if got := tokenAllowed(c.scope, c.method, c.path); got != c.want {
			t.Errorf("%s %s %s = %v, want %v", c.scope, c.method, c.path, got, c.want)
		}
	}
}

func TestMCP_CreateAppAsksWhenItCannotTell(t *testing.T) {
	srv, tokens := mcpServer(t)
	s := mcpConnect(t, srv.URL, tokens["admin"])
	dir := t.TempDir()
	text, isErr := callTool(t, s, "create_app", map[string]any{"work_dir": dir})
	if !isErr || !strings.Contains(text, "no files") {
		t.Fatalf("an empty folder should be called empty, got err=%v %s", isErr, text)
	}
	os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("hi"), 0644)
	text, isErr = callTool(t, s, "create_app", map[string]any{"work_dir": dir})
	if !isErr || !strings.Contains(text, "start command") {
		t.Fatalf("unknown code should ask for a start command, got err=%v %s", isErr, text)
	}
}

func TestMCP_CheckHealthReportsProblems(t *testing.T) {
	srv, tokens := mcpServer(t)
	s := mcpConnect(t, srv.URL, tokens["admin"])
	text, _ := callTool(t, s, "create_app", map[string]any{"name": "bad", "work_dir": t.TempDir(), "start_command": "exit 1"})
	if !strings.Contains(text, `"failed"`) || !strings.Contains(text, "exit status 1") || !strings.Contains(text, "update_app") {
		t.Fatalf("expected the deploy to fail: %s", text)
	}

	read := mcpConnect(t, srv.URL, tokens["read"])
	text, isErr := callTool(t, read, "check_health", nil)
	if isErr || !strings.Contains(text, `"healthy":false`) || !strings.Contains(text, `{"app":"bad","message":`) {
		t.Fatalf("check_health should name the broken app, got err=%v %s", isErr, text)
	}
}

func TestAppURL(t *testing.T) {
	app := appResponse{Name: "web", URLPort: 4000}
	cases := []struct {
		host  string
		caddy bool
		want  string
	}{
		{"203.0.113.7:3000", true, "http://web.203-0-113-7.sslip.io"},
		{"127.0.0.1:3000", true, "http://web.10-0-0-5.sslip.io"},
		{"panel.example.com", false, "http://10.0.0.5:4000"},
	}
	for _, c := range cases {
		if got := appURL(app, c.host, "10.0.0.5", c.caddy); got != c.want {
			t.Errorf("appURL(host %s, caddy %v) = %s, want %s", c.host, c.caddy, got, c.want)
		}
	}
	app.Domains = []string{"example.com"}
	if got := appURL(app, "", "10.0.0.5", true); got != "https://example.com" {
		t.Errorf("own domain should win, got %s", got)
	}
}
