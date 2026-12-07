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
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
)

// TestRemovedClientPathsAreNotPublic checks that the endpoints which only
// the bundled clients used are no longer exempt from authentication.
func TestRemovedClientPathsAreNotPublic(t *testing.T) {
	t.Parallel()

	paths := []string{
		"/api/user/info",
		"/api/user/logout",
		"/api/openapi.json",
		"/api/llm/v1/health",
	}

	v := &Validator{
		Tokens:  &TokenStore{Tokens: make(map[string]*Token)},
		Methods: Methods{APITokens: true},
	}

	for _, path := range paths {
		t.Run(path, func(t *testing.T) {
			t.Parallel()

			if slices.Contains(v.PublicPaths(), path) {
				t.Fatalf("PublicPaths() = %v, unexpectedly contains %q",
					v.PublicPaths(), path)
			}

			h := AuthMiddleware(v, true)(http.HandlerFunc(
				func(w http.ResponseWriter, _ *http.Request) {
					t.Error("handler reached without a token")
					w.WriteHeader(http.StatusOK)
				}))
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
			if rec.Code != http.StatusUnauthorized {
				t.Fatalf("status = %d, want %d", rec.Code,
					http.StatusUnauthorized)
			}
		})
	}
}
