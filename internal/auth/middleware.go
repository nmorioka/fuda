package auth

import (
	"encoding/json"
	"net/http"
	"strings"
)

func extractToken(r *http.Request) string {
	authHeader := strings.TrimSpace(r.Header.Get("Authorization"))
	if authHeader != "" {
		parts := strings.SplitN(authHeader, " ", 2)
		if len(parts) == 2 && strings.EqualFold(parts[0], "Bearer") {
			return strings.TrimSpace(parts[1])
		}
	}
	// Allow query token fallback for SSE EventSource clients that cannot set custom headers.
	if q := strings.TrimSpace(r.URL.Query().Get("token")); q != "" {
		return q
	}
	return ""
}

// RequireTokenMiddleware enforces valid Bearer token authentication on every request (used for MCP).
func RequireTokenMiddleware(authenticator *Authenticator) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodOptions {
				next.ServeHTTP(w, r)
				return
			}
			token := extractToken(r)
			principal, ok := authenticator.Authenticate(token)
			if !ok {
				w.Header().Set("WWW-Authenticate", `Bearer realm="fuda"`)
				writeJSONError(w, http.StatusUnauthorized, "valid Bearer API token is required")
				return
			}
			ctx := WithPrincipal(r.Context(), principal)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// WebAPIMiddleware authenticates Bearer tokens when provided, or injects a local Human principal
// when local unauthenticated UI access is enabled.
func WebAPIMiddleware(authenticator *Authenticator, allowLocalHuman bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodOptions {
				next.ServeHTTP(w, r)
				return
			}
			token := extractToken(r)
			if token != "" {
				principal, ok := authenticator.Authenticate(token)
				if !ok {
					writeJSONError(w, http.StatusUnauthorized, "invalid API token")
					return
				}
				next.ServeHTTP(w, r.WithContext(WithPrincipal(r.Context(), principal)))
				return
			}
			if !allowLocalHuman {
				w.Header().Set("WWW-Authenticate", `Bearer realm="fuda"`)
				writeJSONError(w, http.StatusUnauthorized, "authentication required")
				return
			}
			humanName := strings.TrimSpace(r.Header.Get("X-Fuda-Actor"))
			ctx := WithPrincipal(r.Context(), LocalHumanPrincipal(humanName))
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

func writeJSONError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
}
