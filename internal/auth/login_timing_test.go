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
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"
)

// waitDeadline bounds every wait in these tests, so that a comparison
// left running under s.mu shows up as a failure rather than a hang.
const waitDeadline = 10 * time.Second

// stubComparePassword replaces comparePassword with fn for the rest of
// the test. None of this package's tests run in parallel, so swapping
// the package variable is safe.
func stubComparePassword(t *testing.T, fn func(password, hash string) error) {
	t.Helper()
	orig := comparePassword
	comparePassword = fn
	t.Cleanup(func() { comparePassword = orig })
}

// pauseComparisons makes every comparison against a non-dummy hash
// report on entered and then wait until release is closed. The returned
// function closes release and is safe to call more than once.
func pauseComparisons(t *testing.T, entered chan<- struct{}) (release func()) {
	t.Helper()
	ch := make(chan struct{})
	orig := comparePassword
	stubComparePassword(t, func(password, hash string) error {
		if hash != dummyPasswordHash() {
			entered <- struct{}{}
			<-ch
		}
		return orig(password, hash)
	})
	var once sync.Once
	release = func() { once.Do(func() { close(ch) }) }
	t.Cleanup(release)
	return release
}

func waitFor(t *testing.T, ch <-chan struct{}, what string) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(waitDeadline):
		t.Fatalf("timed out waiting for %s", what)
	}
}

// TestVerifyCredentials_OneComparisonPerAttempt checks that every login
// attempt, whatever its outcome, makes exactly one bcrypt comparison,
// and that an unknown, disabled or locked-out user is compared against
// the dummy hash, so the response time does not reveal which usernames
// exist or which accounts are disabled.
func TestVerifyCredentials_OneComparisonPerAttempt(t *testing.T) {
	var calls, dummyCalls atomic.Int32
	orig := comparePassword
	stubComparePassword(t, func(password, hash string) error {
		calls.Add(1)
		if hash == dummyPasswordHash() {
			dummyCalls.Add(1)
		}
		return orig(password, hash)
	})

	tests := []struct {
		name      string
		setup     func(*testing.T, *UserStore)
		username  string
		password  string
		wantOK    bool
		wantDummy bool
	}{
		{
			name:      "unknown user",
			username:  "nobody",
			password:  "password123",
			wantDummy: true,
		},
		{
			name: "disabled user with correct password",
			setup: func(t *testing.T, s *UserStore) {
				if err := s.DisableUser("testuser"); err != nil {
					t.Fatal(err)
				}
			},
			username:  "testuser",
			password:  "password123",
			wantDummy: true,
		},
		{
			name: "locked-out user with correct password",
			setup: func(t *testing.T, s *UserStore) {
				for i := 0; i < 2; i++ {
					_ = s.VerifyCredentials("testuser", "wrong", 2)
				}
				if s.IsActive("testuser") {
					t.Fatal("account was not locked out")
				}
			},
			username:  "testuser",
			password:  "password123",
			wantDummy: true,
		},
		{
			name:     "wrong password",
			username: "testuser",
			password: "wrongpassword",
		},
		{
			name:     "correct password",
			username: "testuser",
			password: "password123",
			wantOK:   true,
		},
	}

	entryPoints := []struct {
		name  string
		login func(s *UserStore, username, password string) error
	}{
		{"VerifyCredentials", func(s *UserStore, u, p string) error {
			return s.VerifyCredentials(u, p, 2)
		}},
		{"AuthenticateUser", func(s *UserStore, u, p string) error {
			_, _, err := s.AuthenticateUser(u, p, 2)
			return err
		}},
	}

	for _, ep := range entryPoints {
		for _, tt := range tests {
			t.Run(ep.name+"/"+tt.name, func(t *testing.T) {
				store := InitializeUserStore()
				if err := store.AddUser("testuser", "password123", "Test User"); err != nil {
					t.Fatal(err)
				}
				if tt.setup != nil {
					tt.setup(t, store)
				}

				calls.Store(0)
				dummyCalls.Store(0)
				err := ep.login(store, tt.username, tt.password)
				if tt.wantOK != (err == nil) {
					t.Fatalf("login error = %v, want success %v", err, tt.wantOK)
				}
				if got := calls.Load(); got != 1 {
					t.Errorf("bcrypt comparisons = %d, want 1", got)
				}
				wantDummy := int32(0)
				if tt.wantDummy {
					wantDummy = 1
				}
				if got := dummyCalls.Load(); got != wantDummy {
					t.Errorf("dummy comparisons = %d, want %d", got, wantDummy)
				}
			})
		}
	}
}

// TestVerifyCredentials_ConcurrentFailuresAllCounted holds every
// wrong-password comparison open until all of them have started, which
// can only happen if bcrypt runs without the store's lock, and then
// checks that each failure was counted, that the account was locked out
// once the threshold was crossed, and that the lockout revoked its
// credentials only once.
func TestVerifyCredentials_ConcurrentFailuresAllCounted(t *testing.T) {
	const (
		attempts    = 12
		maxAttempts = 5
	)

	store := InitializeUserStore()
	if err := store.AddUser("testuser", "password123", "Test User"); err != nil {
		t.Fatal(err)
	}
	var revocations atomic.Int32
	store.SetRevocationHook(func(string) error {
		revocations.Add(1)
		return nil
	})

	entered := make(chan struct{}, attempts)
	release := pauseComparisons(t, entered)

	errs := make(chan error, attempts)
	for i := 0; i < attempts; i++ {
		go func() {
			errs <- store.VerifyCredentials("testuser", "wrongpassword", maxAttempts)
		}()
	}
	for i := 0; i < attempts; i++ {
		waitFor(t, entered, "concurrent comparisons to start")
	}

	// Whilst every comparison is in progress the store must still answer.
	if !store.IsActive("testuser") {
		t.Error("account disabled before any comparison finished")
	}
	release()

	for i := 0; i < attempts; i++ {
		select {
		case err := <-errs:
			if err == nil {
				t.Error("wrong password was accepted")
			}
		case <-time.After(waitDeadline):
			t.Fatal("timed out waiting for login attempts")
		}
	}

	failed, err := store.GetFailedAttempts("testuser")
	if err != nil {
		t.Fatal(err)
	}
	if failed != attempts {
		t.Errorf("failed attempts = %d, want %d", failed, attempts)
	}
	if store.IsActive("testuser") {
		t.Error("account was not locked out")
	}
	if got := revocations.Load(); got != 1 {
		t.Errorf("revocations = %d, want 1", got)
	}
	if err := store.VerifyCredentials("testuser", "password123", maxAttempts); err == nil {
		t.Error("locked-out account accepted the correct password")
	}
}

// TestVerifyCredentials_UserChangedDuringComparison pauses a login
// part-way through its bcrypt comparison, changes the user from another
// goroutine (which would deadlock if the comparison held the lock), and
// checks that the login is judged against the user as it now stands:
// a correct password for a hash that is no longer current, or for an
// account now disabled or replaced, does not log in or touch the record,
// whilst a wrong password is counted against the user if one remains.
func TestVerifyCredentials_UserChangedDuringComparison(t *testing.T) {
	tests := []struct {
		name         string
		change       func(*UserStore) error
		password     string
		wantFailures int
		wantRemoved  bool
	}{
		{
			name:        "removed, wrong password",
			change:      func(s *UserStore) error { return s.RemoveUser("testuser") },
			password:    "wrongpassword",
			wantRemoved: true,
		},
		{
			name:     "password changed",
			change:   func(s *UserStore) error { return s.UpdateUser("testuser", "newpassword", "") },
			password: "password123",
		},
		{
			name:     "disabled",
			change:   func(s *UserStore) error { return s.DisableUser("testuser") },
			password: "password123",
		},
		{
			name: "removed and re-added",
			change: func(s *UserStore) error {
				if err := s.RemoveUser("testuser"); err != nil {
					return err
				}
				return s.AddUser("testuser", "password123", "Replacement")
			},
			password: "password123",
		},
		{
			name:         "password changed, wrong password",
			change:       func(s *UserStore) error { return s.UpdateUser("testuser", "newpassword", "") },
			password:     "wrongpassword",
			wantFailures: 1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := InitializeUserStore()
			if err := store.AddUser("testuser", "password123", "Test User"); err != nil {
				t.Fatal(err)
			}

			entered := make(chan struct{}, 1)
			release := pauseComparisons(t, entered)

			done := make(chan error, 1)
			go func() {
				done <- store.VerifyCredentials("testuser", tt.password, 5)
			}()
			waitFor(t, entered, "the comparison to start")

			changed := make(chan error, 1)
			go func() { changed <- tt.change(store) }()
			select {
			case err := <-changed:
				if err != nil {
					t.Fatal(err)
				}
			case <-time.After(waitDeadline):
				t.Fatal("changing the user blocked on a login in progress")
			}
			release()

			select {
			case err := <-done:
				if !errors.Is(err, ErrInvalidCredentials) {
					t.Fatalf("login against a user changed during the comparison returned %v, want %v", err, ErrInvalidCredentials)
				}
			case <-time.After(waitDeadline):
				t.Fatal("timed out waiting for the login")
			}

			store.mu.RLock()
			user, exists := store.Users["testuser"]
			var (
				lastLogin *time.Time
				failures  int
			)
			if exists {
				lastLogin, failures = user.LastLogin, user.FailedAttempts
			}
			store.mu.RUnlock()

			if exists == tt.wantRemoved {
				t.Fatalf("user exists = %v after the change, want %v", exists, !tt.wantRemoved)
			}
			if !exists {
				return
			}
			if lastLogin != nil {
				t.Error("failed login recorded a login time")
			}
			if failures != tt.wantFailures {
				t.Errorf("failed attempts = %d, want %d", failures, tt.wantFailures)
			}
		})
	}
}

// warmChildEnv names the environment variable that makes
// TestUserStoreWarmsDummyPasswordHash run one case in a child process.
const warmChildEnv = "PGEDGE_TEST_WARM_DUMMY_HASH"

// TestUserStoreWarmsDummyPasswordHash checks that creating a user store
// generates the dummy hash in the background, so that the first unknown
// or disabled login only compares against it rather than generating it
// first. The hash is generated once per process and other tests trigger
// it, so each constructor is checked in a fresh child process.
func TestUserStoreWarmsDummyPasswordHash(t *testing.T) {
	constructors := map[string]func(t *testing.T){
		"InitializeUserStore": func(t *testing.T) { InitializeUserStore() },
		"LoadUserStore": func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "users.yaml")
			if err := os.WriteFile(path, []byte("users: {}\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := LoadUserStore(path); err != nil {
				t.Fatal(err)
			}
		},
	}

	if name := os.Getenv(warmChildEnv); name != "" {
		construct, ok := constructors[name]
		if !ok {
			t.Fatalf("unknown constructor %q", name)
		}
		if dummyPasswordHashReady.Load() {
			t.Fatal("dummy hash generated before any user store was created")
		}
		construct(t)
		deadline := time.Now().Add(waitDeadline)
		for !dummyPasswordHashReady.Load() {
			if time.Now().After(deadline) {
				t.Fatal("timed out waiting for the dummy hash to be generated")
			}
			time.Sleep(time.Millisecond)
		}
		cost, err := bcrypt.Cost([]byte(dummyPasswordHash()))
		if err != nil {
			t.Fatalf("dummy hash is not a bcrypt hash: %v", err)
		}
		if cost != hashCost {
			t.Fatalf("dummy hash cost = %d, want %d", cost, hashCost)
		}
		return
	}

	t.Parallel()
	for name := range constructors {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			cmd := exec.Command(os.Args[0],
				"-test.run=^TestUserStoreWarmsDummyPasswordHash$")
			cmd.Env = append(os.Environ(), warmChildEnv+"="+name)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("child process failed: %v\n%s", err, out)
			}
		})
	}
}
