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
	"crypto/subtle"
	"encoding/base64"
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

const (
	// DefaultSessionExpiration is the default duration for session tokens
	DefaultSessionExpiration = 24 * time.Hour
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

	// unrevokedSessions holds users whose sessions failed to delete when
	// their access was withdrawn. Their sessions are refused, and the
	// session sweeper retries the deletion, so that enabling the user
	// again cannot bring them back. Guarded by mu.
	unrevokedSessions map[string]struct{}

	// unsavedRevocations maps each user whose OAuth revocation is under
	// way, or failed to save, to the mark it was last given; marks come
	// from revocationMark and never repeat. No fingerprint is recorded
	// for these users, so a restart before the revocation is saved still
	// treats their OAuth state as stale, and the session sweeper retries
	// the revocation. Guarded by mu.
	unsavedRevocations map[string]uint64
	revocationMark     uint64

	// sessions holds password-login sessions. It is a memory store,
	// created on first use, unless SetSessionStore installed another.
	// Guarded by mu.
	sessions SessionStore

	// fingerprints, when set, records each user's password fingerprint
	// for the start-up check on OAuth state; see FingerprintStore.
	// Guarded by mu. fpMu serialises RecordFingerprints.
	fingerprints FingerprintStore
	fpMu         sync.Mutex
}

// SetSessionStore installs the store password-login sessions live in.
// Call it before the store is used; a UserStore with none set keeps
// sessions in memory.
func (s *UserStore) SetSessionStore(ss SessionStore) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.sessions = ss
}

// sessionStore returns the session store, creating the in-memory default
// on first use.
func (s *UserStore) sessionStore() SessionStore {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.sessions == nil {
		s.sessions = NewMemorySessionStore()
	}
	return s.sessions
}

// deleteSessions removes every session of the named users. Failures are
// logged rather than returned, since the callers are revocation paths
// that must carry on, and the user is kept in unrevokedSessions until a
// retry succeeds. Callers must not hold s.mu.
func (s *UserStore) deleteSessions(usernames ...string) {
	ss := s.sessionStore()
	for _, username := range usernames {
		if username == "" {
			continue
		}
		err := ss.DeleteUser(username)
		if err != nil {
			log.Printf("[AUTH] Failed to delete sessions for %q: %v", username, err)
		}
		s.mu.Lock()
		if err != nil {
			if s.unrevokedSessions == nil {
				s.unrevokedSessions = make(map[string]struct{})
			}
			s.unrevokedSessions[username] = struct{}{}
		} else {
			delete(s.unrevokedSessions, username)
		}
		s.mu.Unlock()
	}
}

// retryUnrevokedSessions retries deleting the sessions of users in
// unrevokedSessions. Callers must not hold s.mu.
func (s *UserStore) retryUnrevokedSessions() {
	s.mu.RLock()
	pending := make([]string, 0, len(s.unrevokedSessions))
	for name := range s.unrevokedSessions {
		pending = append(pending, name)
	}
	s.mu.RUnlock()

	s.deleteSessions(pending...)
}

// StartSessionSweeper removes expired sessions every interval until the
// returned function is called, which is safe to call more than once.
func (s *UserStore) StartSessionSweeper(interval time.Duration) (stop func()) {
	if interval <= 0 {
		return func() {}
	}
	done := make(chan struct{})
	var once sync.Once
	ss := s.sessionStore()
	sweep := func(now time.Time) {
		s.retryUnrevokedSessions()
		s.retryUnsavedRevocations()

		// Take the list of enabled users under the lock, then release
		// it before the database call.
		s.mu.RLock()
		active := make([]string, 0, len(s.Users))
		for name, u := range s.Users {
			if u.Enabled {
				active = append(active, name)
			}
		}
		s.mu.RUnlock()

		if err := ss.Sweep(now, active); err != nil {
			log.Printf("[AUTH] Failed to sweep sessions: %v", err)
		}
	}

	// Sweep once before returning, so sessions of users disabled or
	// deleted whilst the server was stopped are gone before it serves
	// anything and cannot return when the user is enabled again.
	sweep(time.Now())

	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case now := <-ticker.C:
				sweep(now)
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

// notifyRevoked ends the password-login sessions of each named user and
// revokes their OAuth access through RevokeOAuth. Callers must not hold
// s.mu.
func (s *UserStore) notifyRevoked(usernames ...string) {
	if len(usernames) == 0 {
		return
	}
	// Password-login sessions go first, so that they are gone before any
	// external hook runs.
	s.deleteSessions(usernames...)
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
// mark has been saved, and the session sweeper retries the rest. With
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

// GenerateSessionToken creates a new random session token
func GenerateSessionToken() (string, error) {
	// Generate 32 bytes of random data
	bytes := make([]byte, 32)
	if _, err := rand.Read(bytes); err != nil {
		return "", fmt.Errorf("failed to generate session token: %w", err)
	}

	// Encode as base64 for easy transmission
	token := base64.URLEncoding.EncodeToString(bytes)
	return token, nil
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
	// revocation hook must not run under it. Sessions live in their own
	// store and are checked against the new users at validation.
	s.mu.Lock()

	// Note which users the reload has withdrawn access from, by removing
	// them from the file or disabling them there, and which it has given
	// a new password, so their credentials can be revoked once the lock
	// is released. A password change ends OAuth grants as well as
	// sessions, as it does across a restart.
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
// changed password ends the user's password-login sessions and OAuth
// grants.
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
// issues no session, which is what callers that mint their own
// credentials, such as the OAuth login page, need.
func (s *UserStore) VerifyCredentials(username, password string, maxFailedAttempts int) error {
	_, err := s.verifyCredentials(username, password, maxFailedAttempts)
	return err
}

// verifyCredentials is VerifyCredentials, additionally returning the
// fingerprint of the password hash that was verified, so a session issued
// afterwards is bound to that hash even if the password changes meanwhile.
//
// Every failure costs exactly one bcrypt comparison: an unknown or
// disabled user is compared against a dummy hash, so the response time
// does not reveal which usernames exist. The comparison runs with s.mu
// released, since bcrypt holding the store's only lock would let one
// burst of login attempts stall every other login and token check.
func (s *UserStore) verifyCredentials(username, password string, maxFailedAttempts int) (string, error) {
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
		return "", ErrInvalidCredentials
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
		// disable does, so it revokes the account's tokens and
		// sessions too.
		if lockedOut {
			s.notifyRevoked(username)
		}
		return "", ErrInvalidCredentials
	}

	// The password matched the hash read earlier, but it only grants a
	// login if that is still the account's hash and the account is
	// still enabled. Otherwise the user was removed, disabled (perhaps
	// by a concurrent lockout) or given a new password in the meantime,
	// and the login fails without touching the record.
	if !exists || !user.Enabled || user.PasswordHash != hash {
		s.mu.Unlock()
		return "", ErrInvalidCredentials
	}

	// Update last login time (this will be persisted)
	now := time.Now()
	user.LastLogin = &now

	// Reset failed attempts counter on successful login
	user.FailedAttempts = 0
	fingerprint := passwordFingerprint(hash)
	s.mu.Unlock()

	return fingerprint, nil
}

// AuthenticateUser verifies credentials and returns a session token
// Returns the token and expiration time on success
// maxFailedAttempts: if > 0, will disable account after N consecutive failed attempts
func (s *UserStore) AuthenticateUser(username, password string, maxFailedAttempts int) (string, time.Time, error) {
	fingerprint, err := s.verifyCredentials(username, password, maxFailedAttempts)
	if err != nil {
		return "", time.Time{}, err
	}

	token, err := GenerateSessionToken()
	if err != nil {
		return "", time.Time{}, err
	}

	// Session valid for the default duration
	now := time.Now()
	expiration := now.Add(DefaultSessionExpiration)

	if err := s.sessionStore().Create(Session{
		TokenHash:           HashToken(token),
		Username:            username,
		PasswordFingerprint: fingerprint,
		CreatedAt:           now,
		ExpiresAt:           expiration,
	}); err != nil {
		log.Printf("[AUTH] Failed to store session for %q: %v", username, err)
		return "", time.Time{}, fmt.Errorf("failed to create session")
	}

	return token, expiration, nil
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

// ValidateSessionToken checks if a session token is valid for a user. A
// session whose user is gone or disabled, or whose password has changed
// since it was issued, is deleted as well as rejected.
func (s *UserStore) ValidateSessionToken(token string) (string, error) {
	ss := s.sessionStore()
	hash := HashToken(token)

	session, found, err := ss.Get(hash)
	if err != nil {
		log.Printf("[AUTH] Failed to look up session: %v", err)
		return "", fmt.Errorf("invalid session token")
	}
	if !found {
		return "", fmt.Errorf("invalid session token")
	}

	if !session.ExpiresAt.After(time.Now()) {
		return "", fmt.Errorf("session has expired")
	}

	s.mu.RLock()
	user, exists := s.Users[session.Username]
	_, unrevoked := s.unrevokedSessions[session.Username]
	var (
		enabled     bool
		fingerprint string
	)
	if exists {
		enabled = user.Enabled
		fingerprint = passwordFingerprint(user.PasswordHash)
	}
	s.mu.RUnlock()

	var reject error
	switch {
	case !exists, unrevoked:
		reject = fmt.Errorf("invalid session token")
	case !enabled:
		reject = fmt.Errorf("user account is disabled")
	case subtle.ConstantTimeCompare([]byte(fingerprint), []byte(session.PasswordFingerprint)) != 1:
		reject = fmt.Errorf("invalid session token")
	}
	if reject != nil {
		if err := ss.Delete(hash); err != nil {
			log.Printf("[AUTH] Failed to delete session: %v", err)
		}
		return "", reject
	}

	return session.Username, nil
}

// EndSession deletes the password-login session token stands for, if
// any. It looks the session up by the hash of token, exactly as
// ValidateSessionToken does, so it can end only the session of whoever
// holds the token; any other token, an API or OAuth token included, is
// not a session and is left alone. Ending an absent session is not an
// error.
func (s *UserStore) EndSession(token string) error {
	if token == "" {
		return nil
	}
	return s.sessionStore().Delete(HashToken(token))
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
