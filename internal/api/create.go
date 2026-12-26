package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"path"
	"regexp"
	"sort"
	"strings"
)

// Caller sends one request to the REST API and returns the body. MCP
// replays through the router; the CLI goes over HTTP.
type Caller func(method, path string, body any) ([]byte, error)

type NewApp struct {
	Name         string            `json:"name,omitempty" jsonschema:"lowercase letters, digits and hyphens; default: the repository name"`
	RepoURL      string            `json:"repo_url,omitempty" jsonschema:"git URL to clone, e.g. https://github.com/you/app"`
	WorkDir      string            `json:"work_dir,omitempty" jsonschema:"run from an existing absolute directory on the server instead of a repo"`
	Branch       string            `json:"branch,omitempty" jsonschema:"default: the repository default"`
	BuildCommand string            `json:"build_command,omitempty" jsonschema:"runs on every deploy; detected from the code when omitted"`
	StartCommand string            `json:"start_command,omitempty" jsonschema:"must listen on $PORT; detected from the code when omitted"`
	HealthPath   string            `json:"health_path,omitempty" jsonschema:"HTTP path that returns 2xx when healthy; enables zero-downtime deploys"`
	Env          map[string]string `json:"env,omitempty" jsonschema:"environment variables, set before the first build"`
}

var notNameChars = regexp.MustCompile(`[^a-z0-9]+`)

/*
CreateAndDeploy takes code to a running deploy: detect how to run it,
install the runtime if the server lacks it, create the app, set its
variables, and start the first deploy. It returns the app id and the
deploy endpoint's response.
*/
func CreateAndDeploy(call Caller, in NewApp, note func(string)) (appID string, started []byte, err error) {
	out, err := call(http.MethodPost, "/api/detect", map[string]string{
		"repo_url": in.RepoURL, "branch": in.Branch, "work_dir": in.WorkDir,
	})
	if err != nil {
		return "", nil, err
	}
	var found detectResponse
	if err := json.Unmarshal(out, &found); err != nil {
		return "", nil, err
	}
	if in.StartCommand == "" {
		if found.Empty {
			return "", nil, errors.New("there are no files there yet, so there is nothing to run")
		}
		if found.Start == "" {
			return "", nil, errors.New("could not tell how to run this code; pass a start command (it must listen on $PORT)")
		}
		in.StartCommand = found.Start
		if in.BuildCommand == "" {
			in.BuildCommand = found.Build
		}
	}
	if in.Name == "" {
		base := strings.TrimSuffix(path.Base(strings.TrimRight(in.RepoURL+in.WorkDir, "/")), ".git")
		in.Name = strings.Trim(notNameChars.ReplaceAllString(strings.ToLower(base), "-"), "-")
	}

	if !found.RuntimeReady {
		note("Installing " + found.Runtime)
		if _, err := call(http.MethodPost, "/api/system/install", map[string]string{"name": found.Runtime}); err != nil {
			return "", nil, err
		}
	}

	note("Creating " + in.Name)
	out, err = call(http.MethodPost, "/api/apps", map[string]string{
		"name": in.Name, "repo_url": in.RepoURL, "work_dir": in.WorkDir, "branch": in.Branch,
		"build_command": in.BuildCommand, "start_command": in.StartCommand, "health_path": in.HealthPath,
	})
	if err != nil {
		return "", nil, err
	}
	var app struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(out, &app); err != nil {
		return "", nil, err
	}

	if len(in.Env) > 0 {
		vars := make([]envEntry, 0, len(in.Env))
		for k, v := range in.Env {
			vars = append(vars, envEntry{Key: k, Value: v})
		}
		sort.Slice(vars, func(i, j int) bool { return vars[i].Key < vars[j].Key })
		if _, err := call(http.MethodPut, "/api/apps/"+app.ID+"/envs", vars); err != nil {
			return app.ID, nil, err
		}
	}

	started, err = call(http.MethodPost, "/api/apps/"+app.ID+"/deploy", nil)
	return app.ID, started, err
}
