/*-------------------------------------------------------------------------
 *
 * pgEdge Natural Language Agent
 *
 * Copyright (c) 2025 - 2026, pgEdge, Inc.
 * This software is released under The PostgreSQL License
 *
 *-------------------------------------------------------------------------
 */

package auth

import (
	"context"
	"encoding/json"
	"net/http"
)

// contextKey is a custom type for context keys to avoid collisions
type contextKey string

const (
	// TokenHashContextKey is the context key for storing the authenticated token hash
	TokenHashContextKey contextKey = "token_hash"

	// IPAddressContextKey is the context key for storing the client IP address
	IPAddressContextKey contextKey = "ip_address"

	// UsernameContextKey is the context key for storing the authenticated username
	UsernameContextKey contextKey = "username"

	// IsAPITokenContextKey is the context key for indicating if auth was via API token
	IsAPITokenContextKey contextKey = "is_api_token"

	// HealthCheckPath is the path for the health check endpoint (bypasses authentication)
	HealthCheckPath = "/health"

	// OAuthMetadataPath and OAuthProtectedResourcePath are the two
	// RFC 8414 and RFC 9728 discovery documents. They bypass
	// authentication whether or not OAuth is switched on, so that a
	// client discovering the server is told plainly that there is no
	// authorisation server here (a 404 from the mux) rather than being
	// challenged for a credential it is trying to work out how to
	// obtain. The strings are repeated from internal/oauth rather than
	// imported, since internal/oauth imports this package.
	OAuthMetadataPath          = "/.well-known/oauth-authorization-server"
	OAuthProtectedResourcePath = "/.well-known/oauth-protected-resource"
)

// GetTokenHashFromContext retrieves the token hash from the request context
// Returns empty string if no token hash is found (e.g., unauthenticated request)
func GetTokenHashFromContext(ctx context.Context) string {
	if hash, ok := ctx.Value(TokenHashContextKey).(string); ok {
		return hash
	}
	return ""
}

// GetIPAddressFromContext retrieves the client IP address from the request context
// Returns empty string if no IP address is found
func GetIPAddressFromContext(ctx context.Context) string {
	if ip, ok := ctx.Value(IPAddressContextKey).(string); ok {
		return ip
	}
	return ""
}

// GetUsernameFromContext retrieves the authenticated username from the request context
// Returns empty string if no username is found (e.g., API token or unauthenticated request)
func GetUsernameFromContext(ctx context.Context) string {
	if username, ok := ctx.Value(UsernameContextKey).(string); ok {
		return username
	}
	return ""
}

// IsAPITokenFromContext checks if the request was authenticated via API token
// Returns false if not set (e.g., an OAuth token or unauthenticated request)
func IsAPITokenFromContext(ctx context.Context) bool {
	if isAPIToken, ok := ctx.Value(IsAPITokenContextKey).(bool); ok {
		return isAPIToken
	}
	return false
}

// JSONErrorResponse represents a JSON error response for API endpoints
type JSONErrorResponse struct {
	Error string `json:"error"`
}

// writeJSONError writes a JSON error response with the given status code and message
func writeJSONError(w http.ResponseWriter, message string, statusCode int) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(statusCode)
	//nolint:errcheck // Error would only occur if connection is closed
	json.NewEncoder(w).Encode(JSONErrorResponse{Error: message})
}

// ExtractIPAddress returns the address of the peer that opened the connection,
// ignoring forwarding headers entirely.
//
// Forwarding headers are deliberately not consulted here: a caller can set them
// for itself, and the reverse proxy configurations we document append to
// X-Forwarded-For rather than replacing it, so its leftmost entry is whatever
// the caller chose to send. Deployments behind a proxy opt into reading a header
// through http.client_ip, which honours it only from a trusted peer; see
// ClientIPResolver.
func ExtractIPAddress(r *http.Request) string {
	return (*ClientIPResolver)(nil).Resolve(r)
}

// AuthMiddleware creates an HTTP middleware that validates API tokens and
// OAuth access tokens through v, subject to the
// credential kinds v.Methods enables.
func AuthMiddleware(v *Validator, enabled bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// Skip authentication if disabled
			if !enabled {
				next.ServeHTTP(w, r)
				return
			}

			// Skip authentication for public endpoints (needed before login)
			for _, p := range v.PublicPaths() {
				if r.URL.Path == p {
					next.ServeHTTP(w, r)
					return
				}
			}

			unauthorized := func(message string) {
				if v.OAuthEnabled() {
					w.Header().Set("WWW-Authenticate", v.ChallengeHeader())
				}
				writeJSONError(w, message, http.StatusUnauthorized)
			}

			// Get token from Authorization header
			authHeader := r.Header.Get("Authorization")
			if authHeader == "" {
				unauthorized("Missing Authorization header")
				return
			}

			// Parse Bearer token
			token, ok := ParseBearer(authHeader)
			if !ok {
				unauthorized("Invalid Authorization header format. Expected: Bearer <token>")
				return
			}

			id, err := v.Validate(token)
			if err != nil {
				unauthorized("Invalid or unknown token")
				return
			}

			r = r.WithContext(v.ContextWithIdentity(r.Context(), id))
			next.ServeHTTP(w, r)
		})
	}
}
