package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/sahithvibudhi/flightdeck/internal/api"
	"github.com/sahithvibudhi/flightdeck/internal/auth"
	"github.com/sahithvibudhi/flightdeck/internal/db"
	"github.com/sahithvibudhi/flightdeck/internal/system"
)

/*
connectLocal returns a caller for the running server's API. Whoever can
read the database is already root here, so the CLI signs itself in
instead of asking for the password.
*/
func connectLocal(dataDir string) (api.Caller, error) {
	database, err := openDB(dataDir)
	if err != nil {
		return nil, err
	}
	defer database.Close()
	cfg, err := db.GetConfig(database)
	if err != nil {
		return nil, errNotSetUp
	}
	token, err := auth.IssueToken(cfg.AdminUsername, cfg.JWTSecret)
	if err != nil {
		return nil, err
	}

	return func(method, path string, body any) ([]byte, error) {
		var payload io.Reader
		if body != nil {
			b, err := json.Marshal(body)
			if err != nil {
				return nil, err
			}
			payload = bytes.NewReader(b)
		}
		req, err := http.NewRequest(method, "http://127.0.0.1:3000"+path, payload)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return nil, errors.New("flightdeck is not running; start it with: sudo systemctl start flightdeck")
		}
		defer resp.Body.Close()
		out, err := io.ReadAll(resp.Body)
		if err != nil {
			return nil, err
		}
		if resp.StatusCode >= 400 {
			var e struct {
				Error string `json:"error"`
			}
			if json.Unmarshal(out, &e) == nil && e.Error != "" {
				return nil, errors.New(e.Error)
			}
			return nil, errors.New(resp.Status)
		}
		return out, nil
	}, nil
}

func get(call api.Caller, path string, v any) error {
	out, err := call(http.MethodGet, path, nil)
	if err != nil {
		return err
	}
	return json.Unmarshal(out, v)
}

func cmdStatus(dataDir string, args []string) error {
	call, err := connectLocal(dataDir)
	if err != nil {
		return err
	}
	var st api.Status
	if err := get(call, "/api/status", &st); err != nil {
		return err
	}

	if len(args) > 0 && args[0] == "--json" {
		b, _ := json.MarshalIndent(st, "", "  ")
		fmt.Println(string(b))
	} else {
		w := tabwriter.NewWriter(os.Stdout, 0, 0, 3, ' ', 0)
		for _, a := range st.Apps {
			fmt.Fprintf(w, "%s\t%s\t%.0f MB\t%s\n", a.Name, a.Status, a.Memory, a.URL)
		}
		w.Flush()
		if len(st.Apps) == 0 {
			fmt.Println("No apps yet. Try: sudo flightdeck deploy https://github.com/you/your-app")
		}
		if s := st.Server; s != nil {
			fmt.Printf("\nserver: CPU %.0f%%, memory %.0f of %.0f MB, disk %.0f of %.0f GB\n",
				s.CPUPercent, s.MemoryUsedMB, s.MemoryTotalMB, s.DiskUsedMB/1024, s.DiskTotalMB/1024)
		}
		for _, p := range st.Problems {
			fmt.Println("problem:", strings.TrimSpace(p.App+" "+p.Message))
			if p.Reason != "" {
				fmt.Println("  its log says:", p.Reason)
			}
		}
	}
	if !st.Healthy {
		os.Exit(1)
	}
	return nil
}

func cmdDeploy(dataDir string, args []string) error {
	if len(args) == 0 {
		return errors.New("usage: flightdeck deploy <repo-url> [name], or flightdeck deploy <app>")
	}
	call, err := connectLocal(dataDir)
	if err != nil {
		return err
	}

	var id string
	var started []byte
	if strings.Contains(args[0], "://") || strings.HasPrefix(args[0], "git@") {
		in := api.NewApp{RepoURL: args[0]}
		if len(args) > 1 {
			in.Name = args[1]
		}
		id, started, err = api.CreateAndDeploy(call, in, func(msg string) { fmt.Println(msg + "...") })
	} else {
		if id, err = findApp(call, args[0]); err == nil {
			started, err = call(http.MethodPost, "/api/apps/"+id+"/deploy", nil)
		}
	}
	if err != nil {
		return err
	}
	return followDeploy(call, id, started)
}

// followDeploy prints the deploy log as it grows, then the outcome.
func followDeploy(call api.Caller, appID string, started []byte) error {
	var dep struct {
		ID      string `json:"deployment_id"`
		Message string `json:"message"`
	}
	json.Unmarshal(started, &dep)
	if dep.ID == "" {
		fmt.Println(dep.Message)
		return nil
	}

	printed := 0
	for {
		var log struct {
			Lines   []string `json:"lines"`
			Running bool     `json:"running"`
		}
		if err := get(call, "/api/apps/"+appID+"/deployments/"+dep.ID+"/logs", &log); err != nil {
			return err
		}
		for ; printed < len(log.Lines); printed++ {
			fmt.Println(log.Lines[printed])
		}
		if !log.Running {
			break
		}
		time.Sleep(300 * time.Millisecond)
	}

	var deps []struct {
		ID     string `json:"id"`
		Status string `json:"status"`
		Detail string `json:"detail"`
	}
	if err := get(call, "/api/apps/"+appID+"/deployments", &deps); err != nil {
		return err
	}
	for _, d := range deps {
		if d.ID == dep.ID && d.Status == "failed" {
			return errors.New("deploy failed: " + d.Detail)
		}
	}

	var app struct {
		Name string `json:"name"`
	}
	var st api.Status
	if get(call, "/api/apps/"+appID, &app) == nil && get(call, "/api/status", &st) == nil {
		for _, a := range st.Apps {
			if a.Name == app.Name && a.URL != "" {
				fmt.Println("\nLive at", a.URL)
			}
		}
	}
	return nil
}

func cmdLogs(dataDir string, args []string) error {
	if len(args) == 0 {
		return errors.New("usage: flightdeck logs <app>")
	}
	call, err := connectLocal(dataDir)
	if err != nil {
		return err
	}
	id, err := findApp(call, args[0])
	if err != nil {
		return err
	}
	var log struct {
		Lines []string `json:"lines"`
	}
	if err := get(call, "/api/apps/"+url.PathEscape(id)+"/logs?lines=200", &log); err != nil {
		return err
	}
	fmt.Println(strings.Join(log.Lines, "\n"))
	return nil
}

func findApp(call api.Caller, name string) (string, error) {
	var apps []struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	if err := get(call, "/api/apps", &apps); err != nil {
		return "", err
	}
	for _, a := range apps {
		if a.Name == name {
			return a.ID, nil
		}
	}
	return "", fmt.Errorf("no app named %q; see: flightdeck status", name)
}

// cmdConnect creates a token and prints the command that connects an agent.
func cmdConnect(dataDir string, args []string) error {
	scope := "deploy"
	if len(args) > 0 {
		scope = args[0]
	}
	if scope != "read" && scope != "deploy" && scope != "admin" {
		return errors.New("choose read (look), deploy (also deploy and restart), or admin (also create apps)")
	}
	database, err := openDB(dataDir)
	if err != nil {
		return err
	}
	defer database.Close()
	cfg, err := db.GetConfig(database)
	if err != nil {
		return errNotSetUp
	}
	token, err := auth.GenerateAPIToken()
	if err != nil {
		return err
	}
	if _, err := db.InsertAPIToken(database, "agent-"+scope, api.HashAPIToken(token), scope); err != nil {
		return err
	}

	endpoint := "http://" + system.ServerIP() + ":3000/mcp"
	if cfg.PanelDomain.Valid && cfg.PanelDomain.String != "" {
		endpoint = "https://" + cfg.PanelDomain.String + "/mcp"
	}
	fmt.Printf(`Run this where your agent runs (Claude Code shown; others take the same URL and header):

  claude mcp add --transport http flightdeck %s --header "Authorization: Bearer %s"

The token has %s access. Revoke it any time on the Agents page.
`, endpoint, token, scope)
	if strings.HasPrefix(endpoint, "http://") {
		fmt.Println("This address is not encrypted. Set a dashboard address on the Server page before using it over the internet.")
	}
	return nil
}
