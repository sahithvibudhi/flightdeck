package proxy

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
)

var caddyAdminURL = "http://localhost:2019"

// AddRoute serves a domain with automatic SSL. Adding an id that already
// exists replaces it in place, so traffic switches without a gap.
func AddRoute(id, domain string, port int) error {
	return putRoute(id, map[string]interface{}{"host": []string{domain}}, port)
}

/*
AddAppRoute gives an app a working address with no DNS setup:
http://<app>.<server-ip-with-dashes>.sslip.io, a public DNS service that
resolves such names to the IP inside them. The pattern accepts any IP
because a server behind NAT doesn't know its public one.

It matches on the Host header instead of Caddy's host matcher, which
would make Caddy request a certificate for the name.
*/
func AddAppRoute(appID, name string, port int) error {
	return putRoute(appRouteID(appID), map[string]interface{}{
		"header_regexp": map[string]interface{}{
			"Host": map[string]string{"pattern": `^` + name + `\.\d+-\d+-\d+-\d+\.sslip\.io(:\d+)?$`},
		},
	}, port)
}

func RemoveAppRoute(appID string) error {
	return RemoveRoute(appRouteID(appID))
}

func appRouteID(appID string) string { return "app-" + appID }

func putRoute(id string, match map[string]interface{}, port int) error {
	body, err := json.Marshal(map[string]interface{}{
		"@id":   id,
		"match": []interface{}{match},
		"handle": []map[string]interface{}{{
			"handler":   "reverse_proxy",
			"upstreams": []map[string]string{{"dial": fmt.Sprintf("localhost:%d", port)}},
		}},
	})
	if err != nil {
		return err
	}

	status, err := send(http.MethodPatch, "/id/"+id, body)
	if err != nil {
		return fmt.Errorf("update caddy route: %w", err)
	}
	if status < 400 {
		return nil
	}

	// PUT inserts at the front, keeping the not-found route last.
	status, err = send(http.MethodPut, "/config/apps/http/servers/srv0/routes/0", body)
	if err != nil {
		return fmt.Errorf("add caddy route: %w", err)
	}
	if status >= 400 {
		return fmt.Errorf("caddy returned %d adding route", status)
	}
	return nil
}

// AddNotFound answers names that no app serves. Caddy's own default is an
// empty 200, which looks like a working blank site.
func AddNotFound() error {
	const id = "not-found"
	RemoveRoute(id)
	body := []byte(`{"@id":"` + id + `","handle":[{"handler":"static_response","status_code":404,"body":"No app here.\n"}]}`)
	status, err := send(http.MethodPost, "/config/apps/http/servers/srv0/routes", body)
	if err != nil {
		return err
	}
	if status >= 400 {
		return fmt.Errorf("caddy returned %d adding the not-found route", status)
	}
	return nil
}

func RemoveRoute(id string) error {
	status, err := send(http.MethodDelete, "/id/"+id, nil)
	if err != nil {
		return fmt.Errorf("remove caddy route: %w", err)
	}
	if status >= 400 && status != http.StatusNotFound {
		return fmt.Errorf("caddy returned %d removing route", status)
	}
	return nil
}

func send(method, path string, body []byte) (int, error) {
	req, err := http.NewRequest(method, caddyAdminURL+path, bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, err
	}
	resp.Body.Close()
	return resp.StatusCode, nil
}
