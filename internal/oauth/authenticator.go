/*-------------------------------------------------------------------------
 *
 * pgEdge Natural Language Agent
 *
 * Copyright (c) 2025 - 2026, pgEdge, Inc.
 * This software is released under The PostgreSQL License
 *
 *-------------------------------------------------------------------------
 */

package oauth

import (
	"context"
	"errors"

	"pgedge-postgres-mcp/internal/auth"
)

// ErrInvalidCredentials is returned by Authenticate when the supplied
// username or password does not match a known user.
var ErrInvalidCredentials = errors.New("oauth: invalid credentials")

// ErrRateLimited is returned by Authenticate when the caller's client IP
// has exceeded the configured rate of failed login attempts.
var ErrRateLimited = errors.New("oauth: rate limited")

// Authenticator verifies a resource owner's credentials during the login
// page flow, returning the subject identifier on success.
//
// Task 4 provides UserStoreAuthenticator, the concrete implementation
// backed by the server's configured user store.
type Authenticator interface {
	Authenticate(ctx context.Context, username, password, clientIP string) (string, error)
}

// UserStoreAuthenticator implements Authenticator against the server's
// in-memory user store, mirroring the behaviour of the authenticate_user
// MCP tool: each attempt is reserved against the client IP on a
// configured RateLimiter before consulting the store, and kept as a
// failure unless the login succeeds, so that repeated bad logins are
// throttled.
type UserStoreAuthenticator struct {
	// Users is the user store to authenticate against.
	Users *auth.UserStore

	// RateLimiter throttles failed login attempts per client IP. It is
	// optional; when nil, or when clientIP is empty, no rate limiting
	// is applied.
	RateLimiter *auth.RateLimiter

	// MaxFailedAttempts is passed through to Users.VerifyCredentials; if
	// greater than zero the account is disabled after that many
	// consecutive failed attempts.
	MaxFailedAttempts int
}

// Authenticate verifies username and password against the user store,
// returning the username as the subject on success.
func (a *UserStoreAuthenticator) Authenticate(ctx context.Context, username, password, clientIP string) (string, error) {
	// The attempt is counted against the address before the password
	// check, so that concurrent attempts already in flight are counted
	// too; a failure keeps its reservation as the recorded failure.
	var reservation *auth.Reservation
	if a.RateLimiter != nil && clientIP != "" {
		r, ok := a.RateLimiter.Reserve(clientIP)
		if !ok {
			return "", ErrRateLimited
		}
		reservation = r
	}

	// VerifyCredentials fails an unknown or disabled username in the
	// same time as a wrong password, so nothing further is needed here
	// to keep the response time from revealing which usernames exist.
	err := a.Users.VerifyCredentials(username, password, a.MaxFailedAttempts)
	if err != nil {
		return "", ErrInvalidCredentials
	}

	// Only this attempt's own reservation is released: other failures
	// recorded against the address are left to age out of the window,
	// since they may belong to guesses at other accounts; see
	// authenticate_user.go.
	reservation.Release()
	return username, nil
}
