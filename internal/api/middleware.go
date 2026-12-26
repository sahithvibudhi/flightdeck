package api

import (
	"context"
	"database/sql"
	"net/http"
	"regexp"
	"strings"

	"github.com/sahithvibudhi/flightdeck/internal/auth"
	"github.com/sahithvibudhi/flightdeck/internal/db"
)

type contextKey string

const userKey contextKey = "user"
const tokenScopeKey contextKey = "tokenScope"
const tokenNameKey contextKey = "tokenName"

// deployTrigger records who asked for a deploy: a person in the dashboard,
// or the API token a script or agent used.
func deployTrigger(r *http.Request) string {
	if name, ok := r.Context().Value(tokenNameKey).(string); ok {
		return "token:" + name
	}
	return "manual"
}

func rollbackTrigger(r *http.Request) string {
	if by := deployTrigger(r); by != "manual" {
		return "rollback:" + by
	}
	return "rollback"
}

// isTokenAuth reports whether the request was authenticated with a scoped
// API token rather than the admin JWT. Handlers use this to withhold
// secrets (like webhook secrets) from token-authenticated responses.
func isTokenAuth(r *http.Request) bool {
	_, ok := r.Context().Value(tokenScopeKey).(string)
	return ok
}

/*
DBAuthMiddleware reads the JWT secret from the database on each request
instead of capturing it at startup. This lets the server boot before
first-run setup has created a config (all requests are rejected until then),
and picks up the secret the moment setup completes without a restart.
*/
func DBAuthMiddleware(database *sql.DB) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			cfg, err := db.GetConfig(database)
			if err != nil {
				http.Error(w, `{"error":"setup required"}`, http.StatusUnauthorized)
				return
			}

			// Scoped API tokens carry the fd_ prefix; everything else is a JWT.
			if token := requestToken(r); strings.HasPrefix(token, "fd_") {
				t, err := db.GetAPITokenByHash(database, HashAPIToken(token))
				if err != nil {
					http.Error(w, `{"error":"invalid or expired token"}`, http.StatusUnauthorized)
					return
				}
				if !tokenAllowed(t.Scope, r.Method, r.URL.Path) {
					http.Error(w, `{"error":"token scope does not allow this"}`, http.StatusForbidden)
					return
				}
				ctx := context.WithValue(r.Context(), tokenScopeKey, t.Scope)
				ctx = context.WithValue(ctx, tokenNameKey, t.Name)
				next.ServeHTTP(w, r.WithContext(ctx))
				return
			}

			AuthMiddleware(cfg.JWTSecret)(next).ServeHTTP(w, r)
		})
	}
}

// requestToken extracts the bearer token without judging its format;
// AuthMiddleware handles error responses for the JWT path.
func requestToken(r *http.Request) string {
	if header := r.Header.Get("Authorization"); header != "" {
		if token := strings.TrimPrefix(header, "Bearer "); token != header {
			return token
		}
		return ""
	}
	return r.URL.Query().Get("token")
}

var deployActionPath = regexp.MustCompile(`^/api/apps/[^/]+/(start|stop|restart|pull|deploy|deployments/[^/]+/rollback)$`)

func tokenAllowed(scope, method, path string) bool {
	// Token management always requires the admin JWT.
	if strings.HasPrefix(path, "/api/tokens") {
		return false
	}
	switch scope {
	case "admin":
		// Everything the dashboard can do, except minting more tokens.
		return true
	}
	// Settings hold panel credentials (git token, notification secrets),
	// so read and deploy scopes stay out.
	if strings.HasPrefix(path, "/api/settings") {
		return false
	}
	switch scope {
	case "read":
		return method == http.MethodGet
	case "deploy":
		if method == http.MethodGet {
			return true
		}
		return method == http.MethodPost && deployActionPath.MatchString(path)
	}
	return false
}

func AuthMiddleware(jwtSecret string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var token string
			header := r.Header.Get("Authorization")
			switch {
			case header != "":
				token = strings.TrimPrefix(header, "Bearer ")
				if token == header {
					http.Error(w, `{"error":"invalid authorization format"}`, http.StatusUnauthorized)
					return
				}
			// EventSource can't set headers, so SSE endpoints pass the token
			// as a query parameter instead.
			case r.URL.Query().Get("token") != "":
				token = r.URL.Query().Get("token")
			default:
				http.Error(w, `{"error":"missing authorization header"}`, http.StatusUnauthorized)
				return
			}

			username, err := auth.VerifyToken(token, jwtSecret)
			if err != nil {
				http.Error(w, `{"error":"invalid or expired token"}`, http.StatusUnauthorized)
				return
			}

			ctx := context.WithValue(r.Context(), userKey, username)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}
