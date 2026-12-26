package api

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/sahithvibudhi/flightdeck/internal/db"
	"github.com/sahithvibudhi/flightdeck/internal/git"
	"github.com/sahithvibudhi/flightdeck/internal/notify"
)

type deploymentResponse struct {
	ID          string  `json:"id"`
	TriggeredBy string  `json:"triggered_by"`
	Status      string  `json:"status"`
	Detail      string  `json:"detail"`
	CommitSHA   string  `json:"commit_sha"`
	CommitMsg   string  `json:"commit_msg"`
	StartedAt   string  `json:"started_at"`
	FinishedAt  *string `json:"finished_at"`
	// Live marks the deployment whose code the app runs.
	Live bool `json:"live,omitempty"`
}

/*
runDeploy records a deployment and runs the pull → build → restart
pipeline in the background. Restarts are zero-downtime when the app has
a health check configured (see Manager.DeployRestart).

Deploys are serialized per app: if one is already running, the request
is coalesced into a single pending re-run that starts when the current
one finishes (queued=true, no deployment recorded yet). This prevents
rapid webhook pushes from racing pulls and builds in the same directory
while still guaranteeing the newest code ends up deployed.
*/
func (h *AppsHandler) runDeploy(app *db.App, trigger string) (depID string, queued bool, err error) {
	return h.startDeploy(app, trigger, "")
}

var errDeployInProgress = fmt.Errorf("a deploy is already running for this app")

/*
startDeploy takes the app's deploy slot and runs the pipeline in the
background. When resetSHA is set the working tree is reset to that
commit instead of pulled (rollback); rollbacks are not coalesced, they
fail fast if a deploy is already running.
*/
func (h *AppsHandler) startDeploy(app *db.App, trigger, resetSHA string) (depID string, queued bool, err error) {
	h.deployMu.Lock()
	if h.deploying[app.ID] {
		if resetSHA != "" {
			h.deployMu.Unlock()
			return "", false, errDeployInProgress
		}
		h.pendingDeploy[app.ID] = trigger
		h.deployMu.Unlock()
		return "", true, nil
	}
	h.deploying[app.ID] = true
	h.deployMu.Unlock()

	depID, err = db.InsertDeployment(h.database, app.ID, trigger)
	if err != nil {
		h.deployMu.Lock()
		delete(h.deploying, app.ID)
		h.deployMu.Unlock()
		return "", false, err
	}

	go h.executeDeploy(app, depID, resetSHA)

	return depID, false, nil
}

func (h *AppsHandler) executeDeploy(app *db.App, depID, resetSHA string) {
	var detail, commitLine string

	// Everything the pipeline prints is watchable live and stored with
	// the deployment afterwards.
	logBuf := h.deployLogs.start(depID)
	// The outcome is stored before the stream closes: watchers read it
	// the moment they see the end.
	finish := func(status, detail string) {
		db.SetDeploymentLog(h.database, depID, logBuf.text())
		db.FinishDeployment(h.database, depID, status, detail)
		h.deployLogs.finish(depID)
	}

	recordCommit := func() {
		if sha, msg, err := git.Head(h.appDir(app)); err == nil {
			db.SetDeploymentCommit(h.database, depID, sha, msg)
			commitLine = sha[:7] + " " + msg
			fmt.Fprintf(logBuf, "=== At commit %s ===\n", commitLine)
		}
	}

	failed := func(msg string) {
		fmt.Fprintf(logBuf, "=== Deploy failed: %s ===\n", msg)
		finish("failed", msg)
		notify.Go(h.database, "Deploy failed: "+app.Name, strings.TrimSpace(commitLine+"\n"+msg))
	}

	switch {
	case resetSHA != "":
		fmt.Fprintf(logBuf, "=== Rolling back to %.7s ===\n", resetSHA)
		if err := git.Reset(h.appDir(app), resetSHA); err != nil {
			failed(err.Error())
			h.finishAndRunPending(app.ID)
			return
		}
		recordCommit()
	case app.RepoURL.Valid:
		fmt.Fprintf(logBuf, "=== Pulling %s (%s) ===\n", app.RepoURL.String, app.Branch.String)
		out, err := git.Update(h.appDir(app), app.RepoURL.String, app.Branch.String, h.gitToken())
		if err != nil {
			failed(err.Error())
			h.finishAndRunPending(app.ID)
			return
		}
		if out = strings.TrimSpace(out); out != "" {
			fmt.Fprintln(logBuf, out)
		}
		detail = out
		recordCommit()
	}

	if err := h.pm.DeployRestart(app, logBuf); err != nil {
		failed(err.Error())
		h.finishAndRunPending(app.ID)
		return
	}

	fmt.Fprintln(logBuf, "=== Deploy complete ===")
	finish("success", detail)
	notify.Go(h.database, "Deploy succeeded: "+app.Name, strings.TrimSpace(commitLine))
	h.finishAndRunPending(app.ID)
}

func (h *AppsHandler) finishAndRunPending(appID string) {
	h.deployMu.Lock()
	delete(h.deploying, appID)
	trigger, hasPending := h.pendingDeploy[appID]
	if hasPending {
		delete(h.pendingDeploy, appID)
	}
	h.deployMu.Unlock()

	if !hasPending {
		return
	}

	// Re-fetch: the app may have been reconfigured (or deleted) while
	// the previous deploy was running.
	app, err := db.GetApp(h.database, appID)
	if err != nil {
		return
	}
	h.runDeploy(app, trigger)
}

func (h *AppsHandler) DeployNow(w http.ResponseWriter, r *http.Request) {
	app, err := db.GetApp(h.database, chi.URLParam(r, "id"))
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "app not found"})
		return
	}

	depID, queued, err := h.runDeploy(app, deployTrigger(r))
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to record deployment"})
		return
	}
	if queued {
		writeJSON(w, http.StatusAccepted, map[string]string{"message": "a deploy is already running — queued another"})
		return
	}

	writeJSON(w, http.StatusAccepted, map[string]string{"deployment_id": depID})
}

func (h *AppsHandler) ListDeployments(w http.ResponseWriter, r *http.Request) {
	app, err := db.GetApp(h.database, chi.URLParam(r, "id"))
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "app not found"})
		return
	}

	deps, err := db.ListDeployments(h.database, app.ID, 20)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to list deployments"})
		return
	}

	resp := make([]deploymentResponse, 0, len(deps))
	live := app.RunningDeployment
	for i := range deps {
		if live == "" && deps[i].Status == "success" {
			live = deps[i].ID
		}
		item := toDeploymentResponse(&deps[i])
		item.Live = deps[i].ID == live
		resp = append(resp, item)
	}
	writeJSON(w, http.StatusOK, resp)
}

func toDeploymentResponse(d *db.Deployment) deploymentResponse {
	item := deploymentResponse{
		ID:          d.ID,
		TriggeredBy: d.TriggeredBy,
		Status:      d.Status,
		Detail:      d.Detail,
		CommitSHA:   d.CommitSHA,
		CommitMsg:   d.CommitMsg,
		StartedAt:   d.StartedAt,
	}
	if d.FinishedAt.Valid {
		item.FinishedAt = &d.FinishedAt.String
	}
	return item
}

// RecentDeployments lists the newest deployments across all apps.
func (h *AppsHandler) RecentDeployments(w http.ResponseWriter, r *http.Request) {
	deps, err := db.ListRecentDeployments(h.database, 20)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to list deployments"})
		return
	}
	type recent struct {
		deploymentResponse
		AppID   string `json:"app_id"`
		AppName string `json:"app_name"`
	}
	resp := make([]recent, 0, len(deps))
	for i := range deps {
		resp = append(resp, recent{toDeploymentResponse(&deps[i].Deployment), deps[i].AppID, deps[i].AppName})
	}
	writeJSON(w, http.StatusOK, resp)
}

/*
Rollback re-deploys a previous successful deployment by resetting the
working tree to its recorded commit, then running the normal restart
pipeline (zero-downtime when the app has a health check). A later pull
or push-to-deploy returns back to the branch tip.
*/
func (h *AppsHandler) Rollback(w http.ResponseWriter, r *http.Request) {
	app, err := db.GetApp(h.database, chi.URLParam(r, "id"))
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "app not found"})
		return
	}

	if !app.RepoURL.Valid {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "rollback needs a git-backed app"})
		return
	}

	depID := chi.URLParam(r, "depID")
	deps, err := db.ListDeployments(h.database, app.ID, 100)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to load deployments"})
		return
	}

	var target *db.Deployment
	for i := range deps {
		if deps[i].ID == depID {
			target = &deps[i]
			break
		}
	}
	if target == nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "deployment not found for this app"})
		return
	}
	if target.CommitSHA == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "that deployment has no recorded commit"})
		return
	}

	newDepID, _, err := h.startDeploy(app, rollbackTrigger(r), target.CommitSHA)
	if err == errDeployInProgress {
		writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to record deployment"})
		return
	}

	writeJSON(w, http.StatusAccepted, map[string]string{"deployment_id": newDepID, "message": "rollback started"})
}

/*
Webhook is the push-to-deploy endpoint: POST /hooks/{id}. It is
unauthenticated (no JWT) but every request must prove knowledge of the
app's webhook secret, either via a GitHub-style HMAC signature
(X-Hub-Signature-256 over the raw body) or a ?secret= query parameter
for plain curl/CI use.
*/
func (h *AppsHandler) Webhook(w http.ResponseWriter, r *http.Request) {
	app, err := db.GetApp(h.database, chi.URLParam(r, "id"))
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "app not found"})
		return
	}

	if app.WebhookSecret == "" {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "webhooks are not enabled for this app"})
		return
	}

	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "failed to read body"})
		return
	}

	if !webhookAuthorized(r, app.WebhookSecret, body) {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "invalid webhook signature"})
		return
	}

	if reason := skipWebhook(r, body, app); reason != "" {
		writeJSON(w, http.StatusOK, map[string]string{"message": reason})
		return
	}

	depID, queued, err := h.runDeploy(app, "webhook")
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to record deployment"})
		return
	}
	if queued {
		writeJSON(w, http.StatusAccepted, map[string]string{"message": "a deploy is already running — queued another"})
		return
	}

	writeJSON(w, http.StatusAccepted, map[string]string{"deployment_id": depID, "message": "deploy started"})
}

func webhookAuthorized(r *http.Request, secret string, body []byte) bool {
	if sig := r.Header.Get("X-Hub-Signature-256"); sig != "" {
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write(body)
		expected := "sha256=" + hex.EncodeToString(mac.Sum(nil))
		return hmac.Equal([]byte(sig), []byte(expected))
	}
	if q := r.URL.Query().Get("secret"); q != "" {
		return hmac.Equal([]byte(q), []byte(secret))
	}
	return false
}

/*
skipWebhook returns why a delivery should not deploy, or "" when it
should. Git hosts send more than pushes to the app's branch: a ping when
the webhook is created, other events, other branches, tags. A call with
no event or ref (curl, CI) always deploys.
*/
func skipWebhook(r *http.Request, body []byte, app *db.App) string {
	if event := r.Header.Get("X-GitHub-Event"); event != "" && event != "push" {
		return "ignored: " + event + " event"
	}

	// GitHub's default content type wraps the JSON in a form field.
	if strings.HasPrefix(r.Header.Get("Content-Type"), "application/x-www-form-urlencoded") {
		if form, err := url.ParseQuery(string(body)); err == nil {
			body = []byte(form.Get("payload"))
		}
	}
	var push struct {
		Ref     string `json:"ref"`
		Deleted bool   `json:"deleted"`
	}
	json.Unmarshal(body, &push)
	if push.Deleted {
		return "ignored: branch deleted"
	}
	if push.Ref != "" && app.Branch.Valid && push.Ref != "refs/heads/"+app.Branch.String {
		return "ignored: push to " + push.Ref + ", this app deploys " + app.Branch.String
	}
	return ""
}
