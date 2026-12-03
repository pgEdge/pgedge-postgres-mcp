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
	"sync"
	"testing"

	"pgedge-postgres-mcp/internal/auth"
)

func newUserStore(t *testing.T) *auth.UserStore {
	t.Helper()
	s := auth.InitializeUserStore()
	if err := s.AddUser("alice", "correct horse", "test"); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestUserStoreAuthenticatorSuccess(t *testing.T) {
	a := &UserStoreAuthenticator{Users: newUserStore(t)}
	sub, err := a.Authenticate(context.Background(), "alice", "correct horse", "192.0.2.1")
	if err != nil || sub != "alice" {
		t.Fatal(sub, err)
	}
}

func TestUserStoreAuthenticatorBadPassword(t *testing.T) {
	a := &UserStoreAuthenticator{Users: newUserStore(t)}
	_, err := a.Authenticate(context.Background(), "alice", "wrong", "192.0.2.1")
	if !errors.Is(err, ErrInvalidCredentials) {
		t.Fatal(err)
	}
	_, err = a.Authenticate(context.Background(), "nobody", "wrong", "192.0.2.1")
	if !errors.Is(err, ErrInvalidCredentials) {
		t.Fatal(err)
	}
}

// TestUserStoreAuthenticatorEqualisesUnknownUser checks that an unknown
// user, a wrong password and a disabled user all fail the same way. The
// dummy bcrypt comparison that keeps their timing equal is made by the
// user store itself and is checked in package auth.
func TestUserStoreAuthenticatorEqualisesUnknownUser(t *testing.T) {
	store := newUserStore(t)
	a := &UserStoreAuthenticator{Users: store}

	if _, err := a.Authenticate(context.Background(), "nobody", "whatever", ""); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("unknown user: %v", err)
	}
	if _, err := a.Authenticate(context.Background(), "alice", "wrong", ""); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("known user, bad password: %v", err)
	}

	if err := store.DisableUser("alice"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Authenticate(context.Background(), "alice", "correct horse", ""); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("disabled user: %v", err)
	}
}

func TestUserStoreAuthenticatorRateLimited(t *testing.T) {
	rl := auth.NewRateLimiter(15, 2)
	defer rl.Stop()
	a := &UserStoreAuthenticator{Users: newUserStore(t), RateLimiter: rl}
	for i := 0; i < 2; i++ {
		_, _ = a.Authenticate(context.Background(), "alice", "wrong", "192.0.2.1")
	}
	_, err := a.Authenticate(context.Background(), "alice", "correct horse", "192.0.2.1")
	if !errors.Is(err, ErrRateLimited) {
		t.Fatal(err)
	}
	// a different address is unaffected
	if _, err := a.Authenticate(context.Background(), "alice", "correct horse", "192.0.2.2"); err != nil {
		t.Fatal(err)
	}
}

// TestUserStoreAuthenticatorSuccessKeepsFailures pins the fix for
// GHSA-pc3g-fh25-w8wr: a successful login must not clear failures
// recorded from the same address, or an attacker holding one valid
// account could interleave logins to it between guesses at another and
// never reach the limit.
func TestUserStoreAuthenticatorSuccessKeepsFailures(t *testing.T) {
	store := newUserStore(t)
	if err := store.AddUser("bob", "battery staple", "test"); err != nil {
		t.Fatal(err)
	}
	rl := auth.NewRateLimiter(15, 3)
	defer rl.Stop()
	a := &UserStoreAuthenticator{Users: store, RateLimiter: rl}
	ctx := context.Background()
	const ip = "192.0.2.1"

	for i := 0; i < 3; i++ {
		if _, err := a.Authenticate(ctx, "bob", "guess", ip); !errors.Is(err, ErrInvalidCredentials) {
			t.Fatalf("guess %d: %v", i, err)
		}
		if i < 2 {
			if _, err := a.Authenticate(ctx, "alice", "correct horse", ip); err != nil {
				t.Fatalf("own login after guess %d: %v", i, err)
			}
		}
	}
	if _, err := a.Authenticate(ctx, "bob", "battery staple", ip); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("expected the address to be rate limited, got %v", err)
	}
}

// TestUserStoreAuthenticatorConcurrentBurstLimited pins the burst half
// of GHSA-pc3g-fh25-w8wr for the OAuth login pages: with a limit of 3,
// exactly 3 of a burst of concurrent wrong guesses from one address may
// reach the password check.
func TestUserStoreAuthenticatorConcurrentBurstLimited(t *testing.T) {
	t.Parallel()
	const limit, callers = 3, 40
	rl := auth.NewRateLimiter(15, limit)
	defer rl.Stop()
	a := &UserStoreAuthenticator{Users: newUserStore(t), RateLimiter: rl}

	start := make(chan struct{})
	errs := make(chan error, callers)
	var wg sync.WaitGroup
	for i := 0; i < callers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, err := a.Authenticate(context.Background(), "alice", "guess", "192.0.2.1")
			errs <- err
		}()
	}
	close(start)
	wg.Wait()
	close(errs)

	checked := 0
	for err := range errs {
		switch {
		case errors.Is(err, ErrInvalidCredentials):
			checked++
		case !errors.Is(err, ErrRateLimited):
			t.Fatalf("unexpected result: %v", err)
		}
	}
	if checked != limit {
		t.Fatalf("%d of %d concurrent guesses reached the password check, want %d", checked, callers, limit)
	}
}

func TestUserStoreAuthenticatorLockout(t *testing.T) {
	a := &UserStoreAuthenticator{Users: newUserStore(t), MaxFailedAttempts: 1}
	_, _ = a.Authenticate(context.Background(), "alice", "wrong", "")
	_, err := a.Authenticate(context.Background(), "alice", "correct horse", "")
	if !errors.Is(err, ErrInvalidCredentials) {
		t.Fatal("locked account should fail generically")
	}
}
