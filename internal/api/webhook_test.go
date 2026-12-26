package api

import (
	"database/sql"
	"net/http/httptest"
	"net/url"
	"testing"

	dbpkg "github.com/sahithvibudhi/flightdeck/internal/db"
)

func TestSkipWebhook(t *testing.T) {
	app := &dbpkg.App{Branch: sql.NullString{String: "main", Valid: true}}
	push := `{"ref":"refs/heads/main"}`
	cases := []struct {
		name, event, contentType, body string
		deploys                        bool
	}{
		{"push to the branch", "push", "application/json", push, true},
		{"form encoded push", "push", "application/x-www-form-urlencoded", "payload=" + url.QueryEscape(push), true},
		{"plain curl", "", "", "", true},
		{"other branch", "push", "application/json", `{"ref":"refs/heads/dev"}`, false},
		{"form encoded other branch", "push", "application/x-www-form-urlencoded", "payload=" + url.QueryEscape(`{"ref":"refs/heads/dev"}`), false},
		{"tag", "push", "application/json", `{"ref":"refs/tags/main"}`, false},
		{"deleted branch", "push", "application/json", `{"ref":"refs/heads/main","deleted":true}`, false},
		{"ping", "ping", "application/json", `{"zen":"x"}`, false},
	}
	for _, c := range cases {
		r := httptest.NewRequest("POST", "/hooks/x", nil)
		r.Header.Set("X-GitHub-Event", c.event)
		r.Header.Set("Content-Type", c.contentType)
		if reason := skipWebhook(r, []byte(c.body), app); (reason == "") != c.deploys {
			t.Errorf("%s: reason %q, want deploys=%v", c.name, reason, c.deploys)
		}
	}
}
