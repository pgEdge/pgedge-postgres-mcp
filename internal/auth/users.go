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
	"crypto/rand"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/crypto/bcrypt"
	"gopkg.in/yaml.v3"
)

// User represents a user account with credentials and metadata
type User struct {
	Username       string     `yaml:"username"`        // Unique username
	PasswordHash   string     `yaml:"password_hash"`   // Bcrypt hash of password
	CreatedAt      time.Time  `yaml:"created_at"`      // When the user was created
	LastLogin      *time.Time `yaml:"last_login"`      // Last successful login (null if never logged in)
	Enabled        bool       `yaml:"enabled"`         // Whether the user is enabled
	Annotation     string     `yaml:"annotation"`      // User note/description
	FailedAttempts int        `yaml:"failed_attempts"` // Count of consecutive failed login attempts
}

// UserStore manages user accounts
type UserStore struct {
	mu      sync.RWMutex     // Protects concurrent access to Users
	Users   map[string]*User `yaml:"users"` // key is username
	path    string           // File path for auto-reloading
	watcher *FileWatcher     // File watcher for auto-reloading

	// onRevoked, when set, is called with the username of a user whose
	// access has just been withdrawn, whether by being disabled,
	// deleted, locked out after too many failed attempts, or removed or
	// disabled in the user file whilst the server was running. main
	// wires it to the OAuth server, so that credentials issued from
	// other credential kinds are revoked with the account rather than
	// remaining usable until they expire. It returns an error when the
	// revocation is not yet saved. It is always called with no lock
	// held.
	onRevoked func(username string) error

	// unsavedRevocations maps each user whose OAuth revocation is under
	// way, or failed to save, to the mark it was last given; marks come
	// from revocationMark and never repeat. No fingerprint is recorded
	// for these users, so a restart before the revocation is saved still
	// treats their OAuth state as stale, and the revocation retry
	// loop retries the revocation. Guarded by mu.
	unsavedRevocations map[string]uint64
	revocationMark     uint64

	// fingerprints, when set, records each user's password fingerprint
	// for the start-up check on OAuth state; see FingerprintStore.
	// Guarded by mu. fpMu serialises RecordFingerprints.
	fingerprints FingerprintStore
	fpMu         sync.Mutex
}

// StartRevocationRetry retries any OAuth revocation that failed to save,
// every interval until the returned function is called, which is safe to
// call more than once. It retries once before returning, so a revocation
// that failed whilst the server was starting is not left waiting for the
// first tick. The queue is held in memory only, so a revocation left
// unsaved by an earlier run is caught instead by the StaleSubjects
// comparison at start-up.
func (s *UserStore) StartRevocationRetry(interval time.Duration) (stop func()) {
	if interval <= 0 {
		return func() {}
	}
	done := make(chan struct{})
	var once sync.Once

	s.retryUnsavedRevocations()

	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ticker.C:
				s.retryUnsavedRevocations()
			}
		}
	}()
	return func() { once.Do(func() { close(done) }) }
}

// SetRevocationHook installs the callback described on
// UserStore.onRevoked. It takes the store's lock, so it is safe to call
// after the file watcher has been started, which matters because the
// OAuth server the hook calls into is built later than the user store.
func (s *UserStore) SetRevocationHook(fn func(username string) error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.onRevoked = fn
}

// notifyRevoked revokes the OAuth access of each named user through
// RevokeOAuth. Callers must not hold s.mu.
func (s *UserStore) notifyRevoked(usernames ...string) {
	if len(usernames) == 0 {
		return
	}
	s.RevokeOAuth(usernames...)
}

// markRevocationLocked gives each named user a new mark in
// unsavedRevocations. Callers must hold s.mu for writing, and mark a
// user in the same critical section that changes the user's password,
// so that no fingerprint write can see the new password unmarked.
func (s *UserStore) markRevocationLocked(usernames ...string) {
	for _, username := range usernames {
		if username == "" {
			continue
		}
		if s.unsavedRevocations == nil {
			s.unsavedRevocations = make(map[string]uint64)
		}
		s.revocationMark++
		s.unsavedRevocations[username] = s.revocationMark
	}
}

// RevokeOAuth passes each named user to the revocation hook, and returns
// those whose revocation the hook could not save. Each user stays in
// unsavedRevocations until a revocation begun after the user's latest
// mark has been saved, and the revocation retry loop retries the rest. With
// no hook installed there is nothing to revoke. Callers must not hold
// s.mu.
func (s *UserStore) RevokeOAuth(usernames ...string) (unsaved []string) {
	type pending struct {
		name string
		mark uint64
	}
	s.mu.Lock()
	hook := s.onRevoked
	todo := make([]pending, 0, len(usernames))
	for _, username := range usernames {
		if username == "" {
			continue
		}
		mark, ok := s.unsavedRevocations[username]
		if !ok {
			s.markRevocationLocked(username)
			mark = s.unsavedRevocations[username]
		}
		todo = append(todo, pending{username, mark})
	}
	s.mu.Unlock()

	for _, p := range todo {
		if hook != nil {
			if err := hook(p.name); err != nil {
				log.Printf("[AUTH] Failed to save the revocation of OAuth access for %q: %v", p.name, err)
				unsaved = append(unsaved, p.name)
				continue
			}
		}
		s.mu.Lock()
		if s.unsavedRevocations[p.name] == p.mark {
			delete(s.unsavedRevocations, p.name)
		}
		s.mu.Unlock()
	}
	return unsaved
}

// retryUnsavedRevocations retries the OAuth revocation of every user in
// unsavedRevocations, then records fingerprints for those now saved.
// Callers must not hold s.mu.
func (s *UserStore) retryUnsavedRevocations() {
	s.mu.RLock()
	pending := make([]string, 0, len(s.unsavedRevocations))
	for name := range s.unsavedRevocations {
		pending = append(pending, name)
	}
	s.mu.RUnlock()
	if len(pending) == 0 {
		return
	}
	if len(s.RevokeOAuth(pending...)) < len(pending) {
		s.recordFingerprints()
	}
}

// IsActive reports whether username names a user that exists and is
// enabled, which is the condition every credential kind requires before
// it will honour a token standing in that user's name.
func (s *UserStore) IsActive(username string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()

	user, exists := s.Users[username]
	return exists && user.Enabled
}

// BcryptCost is the cost factor used for every password hash this
// package generates.
const BcryptCost = 12

// hashCost is the cost HashPassword uses. It is BcryptCost except in this
// package's tests, which lower it so that the race detector, which slows
// bcrypt by an order of magnitude, does not push them past the timeout.
var hashCost = BcryptCost

// dummyPasswordHash returns a bcrypt hash of an unguessable value,
// generated once at the cost HashPassword uses. It is generated lazily
// rather than at package initialisation, since a cost-12 hash takes a
// noticeable fraction of a second, and warmDummyPasswordHash starts it
// in the background when a user store is created, so that the first
// failed login does not pay for generating it as well as comparing it.
var dummyPasswordHash = sync.OnceValue(func() string {
	defer dummyPasswordHashReady.Store(true)
	h, err := bcrypt.GenerateFromPassword([]byte(rand.Text()), hashCost)
	if err != nil {
		return ""
	}
	return string(h)
})

// dummyPasswordHashReady reports whether dummyPasswordHash has finished
// generating, without waiting for it or starting it.
var dummyPasswordHashReady atomic.Bool

// warmDummyPasswordHashOnce ensures at most one warming goroutine is
// started per process, however many user stores are created.
var warmDummyPasswordHashOnce sync.Once

// warmDummyPasswordHash starts generating the dummy hash in a goroutine
// if it has not already been started. The goroutine only calls
// dummyPasswordHash, so it ends once the hash is generated, and a login
// that arrives first simply waits for the same generation to finish.
func warmDummyPasswordHash() {
	warmDummyPasswordHashOnce.Do(func() {
		go dummyPasswordHash()
	})
}

// comparePassword is the single bcrypt comparison every login attempt
// makes, against the user's hash or, for an unknown or disabled user,
// the dummy one. It is a variable only so that tests can count the
// comparisons and pause one whilst it runs.
var comparePassword = VerifyPassword

// equaliseFailedLogin spends the time a real password check would have
// cost, for a username rejected without reaching bcrypt because it is
// unknown or disabled, so the response time does not tell the caller
// which case applied.
func equaliseFailedLogin(password string) {
	if h := dummyPasswordHash(); h != "" {
		_ = comparePassword(password, h)
	}
}

// HashPassword creates a bcrypt hash of the password at BcryptCost.
func HashPassword(password string) (string, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), hashCost)
	if err != nil {
		return "", fmt.Errorf("failed to hash password: %w", err)
	}
	return string(hash), nil
}

// VerifyPassword checks if the provided password matches the hash
func VerifyPassword(password, hash string) error {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(password))
}

// LoadUserStore loads users from a YAML file
func LoadUserStore(path string) (*UserStore, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	var store UserStore
	if err := yaml.Unmarshal(data, &store); err != nil {
		return nil, fmt.Errorf("failed to parse user file: %w", err)
	}

	if store.Users == nil {
		store.Users = make(map[string]*User)
	}

	store.path = path // Store path for auto-reloading

	warmDummyPasswordHash()
	return &store, nil
}

// Reload reloads the user store from disk
func (s *UserStore) Reload() error {
	if s.path == "" {
		return fmt.Errorf("no path set for user store")
	}

	data, err := os.ReadFile(s.path)
	if err != nil {
		return fmt.Errorf("failed to read user file: %w", err)
	}

	var newStore UserStore
	if err := yaml.Unmarshal(data, &newStore); err != nil {
		return fmt.Errorf("failed to parse user file: %w", err)
	}

	if newStore.Users == nil {
		newStore.Users = make(map[string]*User)
	}

	// Update the store with new data (with write lock). The lock is
	// released explicitly at the end, rather than by defer, because the
	// revocation hook must not run under it.
	s.mu.Lock()

	// Note which users the reload has withdrawn access from, by removing
	// them from the file or disabling them there, and which it has given
	// a new password, so their credentials can be revoked once the lock
	// is released. A password change ends OAuth grants, as it does
	// across a restart.
	var revoked []string
	for username, user := range s.Users {
		replacement, exists := newStore.Users[username]
		switch {
		case exists && replacement.PasswordHash != user.PasswordHash:
			revoked = append(revoked, username)
		case !user.Enabled:
		case !exists || !replacement.Enabled:
			revoked = append(revoked, username)
		}
	}

	s.Users = newStore.Users
	s.markRevocationLocked(revoked...)
	s.mu.Unlock()

	s.notifyRevoked(revoked...)
	s.recordFingerprints()
	return nil
}

// SaveUserStore saves users to a YAML file
func SaveUserStore(path string, store *UserStore) error {
	data, err := yaml.Marshal(store)
	if err != nil {
		return fmt.Errorf("failed to marshal users: %w", err)
	}

	// Create directory if it doesn't exist
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return fmt.Errorf("failed to create directory: %w", err)
	}

	// Write with restrictive permissions (owner read/write only)
	if err := os.WriteFile(path, data, 0600); err != nil {
		return fmt.Errorf("failed to write user file: %w", err)
	}

	return nil
}

// AddUser adds a new user to the store
func (s *UserStore) AddUser(username, password, annotation string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.Users == nil {
		s.Users = make(map[string]*User)
	}

	if _, exists := s.Users[username]; exists {
		return fmt.Errorf("user '%s' already exists", username)
	}

	// Hash the password
	passwordHash, err := HashPassword(password)
	if err != nil {
		return err
	}

	s.Users[username] = &User{
		Username:     username,
		PasswordHash: passwordHash,
		CreatedAt:    time.Now(),
		LastLogin:    nil,
		Enabled:      true,
		Annotation:   annotation,
	}

	return nil
}

// UpdateUser updates an existing user's password and/or annotation. A
// changed password ends the user's OAuth grants.
func (s *UserStore) UpdateUser(username, newPassword, newAnnotation string) error {
	s.mu.Lock()

	user, exists := s.Users[username]
	if !exists {
		s.mu.Unlock()
		return fmt.Errorf("user '%s' not found", username)
	}

	if newPassword != "" {
		passwordHash, err := HashPassword(newPassword)
		if err != nil {
			s.mu.Unlock()
			return err
		}
		user.PasswordHash = passwordHash
		s.markRevocationLocked(username)
	}

	if newAnnotation != "" {
		user.Annotation = newAnnotation
	}
	s.mu.Unlock()

	if newPassword != "" {
		s.notifyRevoked(username)
		s.recordFingerprints()
	}
	return nil
}

// RemoveUser removes a user from the store
func (s *UserStore) RemoveUser(username string) error {
	s.mu.Lock()

	if s.Users == nil {
		s.mu.Unlock()
		return fmt.Errorf("user '%s' not found", username)
	}

	if _, exists := s.Users[username]; !exists {
		s.mu.Unlock()
		return fmt.Errorf("user '%s' not found", username)
	}

	delete(s.Users, username)
	s.markRevocationLocked(username)
	s.mu.Unlock()

	// A deleted user keeps nothing: any OAuth token standing in its
	// name is revoked now rather than at its own expiry.
	s.notifyRevoked(username)
	s.recordFingerprints()
	return nil
}

// ErrInvalidCredentials is the only error a failed password check
// returns, whether the username is unknown, the account is disabled
// (manually or by lockout), or the password is wrong, so that a caller
// who is not yet authenticated cannot learn which usernames exist or
// which accounts are disabled.
var ErrInvalidCredentials = errors.New("invalid username or password")

// VerifyCredentials checks the username and password, counting failures
// and locking the account out after maxFailedAttempts (when > 0), and on
// success records the login time and resets the failure counter. It
// issues no credential of its own, which is what callers that mint their
// own, such as the OAuth login page, need.
//
// Every failure costs exactly one bcrypt comparison: an unknown or
// disabled user is compared against a dummy hash, so the response time
// does not reveal which usernames exist. The comparison runs with s.mu
// released, since bcrypt holding the store's only lock would let one
// burst of login attempts stall every other login and token check.
func (s *UserStore) VerifyCredentials(username, password string, maxFailedAttempts int) error {
	s.mu.Lock()

	// An unknown user and a disabled one fail with the same error as a
	// wrong password, since this is reached by callers who are not yet
	// authenticated. A disabled account's own password is deliberately
	// not checked, so a correct guess is not confirmed either; the
	// password is compared against the dummy hash instead, so that the
	// response takes as long as any other failed login.
	user, exists := s.Users[username]
	if !exists || !user.Enabled {
		s.mu.Unlock()
		equaliseFailedLogin(password)
		return ErrInvalidCredentials
	}

	hash := user.PasswordHash
	s.mu.Unlock()

	verifyErr := comparePassword(password, hash)

	// The user may have been changed, disabled, locked out or removed,
	// or the whole map replaced by a reload, whilst the lock was
	// released, so the record is looked up afresh rather than trusted.
	s.mu.Lock()
	user, exists = s.Users[username]

	if verifyErr != nil {
		// Every failure is counted against whichever record now holds
		// the name, even one that was disabled or given a new password
		// meanwhile, so that concurrent attempts cannot slip past the
		// lockout threshold. Only the attempt that crosses it disables
		// the account and revokes its credentials.
		lockedOut := false
		if exists {
			user.FailedAttempts++
			if maxFailedAttempts > 0 && user.Enabled && user.FailedAttempts >= maxFailedAttempts {
				user.Enabled = false
				lockedOut = true
			}
		}
		s.mu.Unlock()

		// An automatic lockout withdraws access just as a manual
		// disable does, so it revokes the account's OAuth
		// tokens too.
		if lockedOut {
			s.notifyRevoked(username)
		}
		return ErrInvalidCredentials
	}

	// The password matched the hash read earlier, but it only grants a
	// login if that is still the account's hash and the account is
	// still enabled. Otherwise the user was removed, disabled (perhaps
	// by a concurrent lockout) or given a new password in the meantime,
	// and the login fails without touching the record.
	if !exists || !user.Enabled || user.PasswordHash != hash {
		s.mu.Unlock()
		return ErrInvalidCredentials
	}

	// Update last login time (this will be persisted)
	now := time.Now()
	user.LastLogin = &now

	// Reset failed attempts counter on successful login
	user.FailedAttempts = 0
	s.mu.Unlock()

	return nil
}

// ResetFailedAttempts resets the failed login attempts counter for a user
func (s *UserStore) ResetFailedAttempts(username string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	user, exists := s.Users[username]
	if !exists {
		return fmt.Errorf("user '%s' not found", username)
	}

	user.FailedAttempts = 0
	return nil
}

// GetFailedAttempts returns the number of failed login attempts for a user
func (s *UserStore) GetFailedAttempts(username string) (int, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	user, exists := s.Users[username]
	if !exists {
		return 0, fmt.Errorf("user '%s' not found", username)
	}

	return user.FailedAttempts, nil
}

// ListUsers returns all users with their metadata
func (s *UserStore) ListUsers() []*UserInfo {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if s.Users == nil {
		return []*UserInfo{}
	}

	result := make([]*UserInfo, 0, len(s.Users))

	for _, user := range s.Users {
		result = append(result, &UserInfo{
			Username:   user.Username,
			CreatedAt:  user.CreatedAt,
			LastLogin:  user.LastLogin,
			Enabled:    user.Enabled,
			Annotation: user.Annotation,
		})
	}

	return result
}

// UserInfo is a display-friendly representation of a user
type UserInfo struct {
	Username   string
	CreatedAt  time.Time
	LastLogin  *time.Time
	Enabled    bool
	Annotation string
}

// GetDefaultUserPath returns the default user file path
// Searches /etc/pgedge/ first, then binary directory
func GetDefaultUserPath(binaryPath string) string {
	systemPath := "/etc/pgedge/postgres-mcp-users.yaml"
	if _, err := os.Stat(systemPath); err == nil {
		return systemPath
	}

	dir := filepath.Dir(binaryPath)
	return filepath.Join(dir, "postgres-mcp-users.yaml")
}

// InitializeUserStore creates a new empty user store
func InitializeUserStore() *UserStore {
	warmDummyPasswordHash()
	return &UserStore{
		Users: make(map[string]*User),
	}
}

// EnableUser enables a user account
func (s *UserStore) EnableUser(username string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	user, exists := s.Users[username]
	if !exists {
		return fmt.Errorf("user '%s' not found", username)
	}
	user.Enabled = true
	return nil
}

// DisableUser disables a user account
func (s *UserStore) DisableUser(username string) error {
	s.mu.Lock()

	user, exists := s.Users[username]
	if !exists {
		s.mu.Unlock()
		return fmt.Errorf("user '%s' not found", username)
	}
	user.Enabled = false
	s.mu.Unlock()

	// Disabling is meant to take effect at once, so the account's
	// existing OAuth tokens go with it.
	s.notifyRevoked(username)
	return nil
}

// StartWatching starts watching the user file for changes
func (s *UserStore) StartWatching() error {
	if s.path == "" {
		return fmt.Errorf("no path set for user store")
	}

	watcher, err := NewFileWatcher(s.path, s.Reload)
	if err != nil {
		return err
	}

	s.watcher = watcher
	s.watcher.Start()
	return nil
}

// StopWatching stops watching the user file for changes
func (s *UserStore) StopWatching() {
	if s.watcher != nil {
		s.watcher.Stop()
		s.watcher = nil
	}
}
