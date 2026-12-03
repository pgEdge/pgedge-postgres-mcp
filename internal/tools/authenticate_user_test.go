/*-------------------------------------------------------------------------
 *
 * pgEdge Natural Language Agent
 *
 * Copyright (c) 2025 - 2026, pgEdge, Inc.
 * This software is released under The PostgreSQL License
 *
 *-------------------------------------------------------------------------
 */

package tools

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"

	"pgedge-postgres-mcp/internal/auth"
)

func TestAuthenticateUserTool_Definition(t *testing.T) {
	tool := AuthenticateUserTool(nil, nil, 5)

	if tool.Definition.Name != "authenticate_user" {
		t.Errorf("expected name 'authenticate_user', got %q", tool.Definition.Name)
	}

	if tool.Definition.Description == "" {
		t.Error("expected non-empty description")
	}

	// Check required parameters
	if len(tool.Definition.InputSchema.Required) != 2 {
		t.Errorf("expected 2 required parameters, got %d", len(tool.Definition.InputSchema.Required))
	}

	requiredParams := make(map[string]bool)
	for _, param := range tool.Definition.InputSchema.Required {
		requiredParams[param] = true
	}

	if !requiredParams["username"] {
		t.Error("expected 'username' to be required")
	}
	if !requiredParams["password"] {
		t.Error("expected 'password' to be required")
	}
}

func TestAuthenticateUserTool_MissingUserStore(t *testing.T) {
	// Create tool without user store
	tool := AuthenticateUserTool(nil, nil, 5)

	args := map[string]interface{}{
		"username": "testuser",
		"password": "testpass",
	}

	_, err := tool.Handler(args)
	if err == nil {
		t.Error("expected error when user store is nil")
	}

	if !strings.Contains(err.Error(), "not configured") {
		t.Errorf("expected 'not configured' error, got: %v", err)
	}
}

func TestAuthenticateUserTool_MissingUsername(t *testing.T) {
	userStore := auth.InitializeUserStore()
	tool := AuthenticateUserTool(userStore, nil, 5)

	args := map[string]interface{}{
		"password": "testpass",
	}

	_, err := tool.Handler(args)
	if err == nil {
		t.Error("expected error when username is missing")
	}

	if !strings.Contains(err.Error(), "username is required") {
		t.Errorf("expected 'username is required' error, got: %v", err)
	}
}

func TestAuthenticateUserTool_MissingPassword(t *testing.T) {
	userStore := auth.InitializeUserStore()
	tool := AuthenticateUserTool(userStore, nil, 5)

	args := map[string]interface{}{
		"username": "testuser",
	}

	_, err := tool.Handler(args)
	if err == nil {
		t.Error("expected error when password is missing")
	}

	if !strings.Contains(err.Error(), "password is required") {
		t.Errorf("expected 'password is required' error, got: %v", err)
	}
}

func TestAuthenticateUserTool_EmptyUsername(t *testing.T) {
	userStore := auth.InitializeUserStore()
	tool := AuthenticateUserTool(userStore, nil, 5)

	args := map[string]interface{}{
		"username": "",
		"password": "testpass",
	}

	_, err := tool.Handler(args)
	if err == nil {
		t.Error("expected error when username is empty")
	}

	if !strings.Contains(err.Error(), "non-empty string") {
		t.Errorf("expected 'non-empty string' error, got: %v", err)
	}
}

func TestAuthenticateUserTool_EmptyPassword(t *testing.T) {
	userStore := auth.InitializeUserStore()
	tool := AuthenticateUserTool(userStore, nil, 5)

	args := map[string]interface{}{
		"username": "testuser",
		"password": "",
	}

	_, err := tool.Handler(args)
	if err == nil {
		t.Error("expected error when password is empty")
	}

	if !strings.Contains(err.Error(), "non-empty string") {
		t.Errorf("expected 'non-empty string' error, got: %v", err)
	}
}

func TestAuthenticateUserTool_InvalidUsernameType(t *testing.T) {
	userStore := auth.InitializeUserStore()
	tool := AuthenticateUserTool(userStore, nil, 5)

	args := map[string]interface{}{
		"username": 123, // Invalid type
		"password": "testpass",
	}

	_, err := tool.Handler(args)
	if err == nil {
		t.Error("expected error when username is wrong type")
	}
}

func TestAuthenticateUserTool_InvalidPasswordType(t *testing.T) {
	userStore := auth.InitializeUserStore()
	tool := AuthenticateUserTool(userStore, nil, 5)

	args := map[string]interface{}{
		"username": "testuser",
		"password": 123, // Invalid type
	}

	_, err := tool.Handler(args)
	if err == nil {
		t.Error("expected error when password is wrong type")
	}
}

// TestAuthenticateUserTool_AuthenticationFailed checks that the tool,
// which unauthenticated callers can reach, returns one identical error
// for a wrong password, an unknown user and a disabled user, so it does
// not reveal which usernames exist or which accounts are disabled.
func TestAuthenticateUserTool_AuthenticationFailed(t *testing.T) {
	const want = "authentication failed: invalid username or password"

	tests := []struct {
		name     string
		disable  bool
		username string
		password string
	}{
		{name: "wrong password", username: "testuser", password: "wrongpassword"},
		{name: "unknown user", username: "nonexistent", password: "correctpassword"},
		{name: "disabled user", disable: true, username: "testuser", password: "correctpassword"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			userStore := auth.InitializeUserStore()
			if err := userStore.AddUser("testuser", "correctpassword", "test user"); err != nil {
				t.Fatalf("failed to add user: %v", err)
			}
			if tt.disable {
				if err := userStore.DisableUser("testuser"); err != nil {
					t.Fatalf("failed to disable user: %v", err)
				}
			}

			tool := AuthenticateUserTool(userStore, nil, 5)
			_, err := tool.Handler(map[string]interface{}{
				"username": tt.username,
				"password": tt.password,
			})
			if err == nil {
				t.Fatal("expected authentication to fail")
			}
			if err.Error() != want {
				t.Errorf("error = %q, want %q", err.Error(), want)
			}
		})
	}
}

func TestAuthenticateUserTool_Success(t *testing.T) {
	userStore := auth.InitializeUserStore()
	// Add a user with known password
	err := userStore.AddUser("testuser", "correctpassword", "test user")
	if err != nil {
		t.Fatalf("failed to add user: %v", err)
	}

	tool := AuthenticateUserTool(userStore, nil, 5)

	args := map[string]interface{}{
		"username": "testuser",
		"password": "correctpassword",
	}

	response, err := tool.Handler(args)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if response.IsError {
		t.Error("expected success response")
	}

	if len(response.Content) == 0 {
		t.Fatal("expected response content")
	}

	// Parse the JSON response
	var result map[string]interface{}
	if err := json.Unmarshal([]byte(response.Content[0].Text), &result); err != nil {
		t.Fatalf("failed to parse response JSON: %v", err)
	}

	if result["success"] != true {
		t.Error("expected success=true in response")
	}

	if result["session_token"] == nil || result["session_token"] == "" {
		t.Error("expected non-empty session_token in response")
	}

	if result["message"] != "Authentication successful" {
		t.Errorf("expected 'Authentication successful' message, got %v", result["message"])
	}
}

func TestAuthenticateUserTool_WithRateLimiter(t *testing.T) {
	userStore := auth.InitializeUserStore()
	rateLimiter := auth.NewRateLimiter(5, 60) // 5 attempts per 60 seconds

	// Add a user
	err := userStore.AddUser("testuser", "correctpassword", "test user")
	if err != nil {
		t.Fatalf("failed to add user: %v", err)
	}

	tool := AuthenticateUserTool(userStore, rateLimiter, 5)

	// Create context with IP address
	ctx := context.WithValue(context.Background(), auth.IPAddressContextKey, "192.168.1.1")

	args := map[string]interface{}{
		"__context": ctx,
		"username":  "testuser",
		"password":  "correctpassword",
	}

	// First attempt should succeed
	response, err := tool.Handler(args)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if response.IsError {
		t.Error("expected success response")
	}
}

// TestAuthenticateUserTool_SuccessKeepsFailures pins the fix for
// GHSA-pc3g-fh25-w8wr: a successful login must not clear failures
// recorded from the same address against other usernames.
func TestAuthenticateUserTool_SuccessKeepsFailures(t *testing.T) {
	userStore := auth.InitializeUserStore()
	for _, u := range []string{"attacker", "victim"} {
		if err := userStore.AddUser(u, u+"-password", "test user"); err != nil {
			t.Fatalf("failed to add user %s: %v", u, err)
		}
	}
	rateLimiter := auth.NewRateLimiter(15, 3)
	defer rateLimiter.Stop()
	tool := AuthenticateUserTool(userStore, rateLimiter, 0)
	ctx := context.WithValue(context.Background(), auth.IPAddressContextKey, "192.0.2.1")

	login := func(username, password string) error {
		_, err := tool.Handler(map[string]interface{}{
			"__context": ctx,
			"username":  username,
			"password":  password,
		})
		return err
	}

	for i := 0; i < 3; i++ {
		if err := login("victim", "guess"); err == nil {
			t.Fatalf("guess %d unexpectedly succeeded", i)
		}
		if i < 2 {
			if err := login("attacker", "attacker-password"); err != nil {
				t.Fatalf("own login after guess %d: %v", i, err)
			}
		}
	}

	err := login("victim", "victim-password")
	if err == nil || !strings.Contains(err.Error(), "too many failed authentication attempts") {
		t.Fatalf("expected the address to be rate limited, got %v", err)
	}
}

// TestAuthenticateUserTool_ConcurrentBurstLimited pins the burst half
// of GHSA-pc3g-fh25-w8wr: with a limit of 3, a burst of concurrent wrong
// guesses from one address must have exactly 3 reach the password
// check, rather than every one that started before the first failure
// was recorded.
func TestAuthenticateUserTool_ConcurrentBurstLimited(t *testing.T) {
	t.Parallel()
	userStore := auth.InitializeUserStore()
	if err := userStore.AddUser("victim", "victim-password", "test user"); err != nil {
		t.Fatalf("failed to add user: %v", err)
	}
	const limit, callers = 3, 40
	rateLimiter := auth.NewRateLimiter(15, limit)
	defer rateLimiter.Stop()
	tool := AuthenticateUserTool(userStore, rateLimiter, 0)
	ctx := context.WithValue(context.Background(), auth.IPAddressContextKey, "192.0.2.1")

	start := make(chan struct{})
	errs := make(chan error, callers)
	var wg sync.WaitGroup
	for i := 0; i < callers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, err := tool.Handler(map[string]interface{}{
				"__context": ctx,
				"username":  "victim",
				"password":  "guess",
			})
			errs <- err
		}()
	}
	close(start)
	wg.Wait()
	close(errs)

	checked := 0
	for err := range errs {
		switch {
		case err == nil:
			t.Fatal("a wrong guess succeeded")
		case strings.Contains(err.Error(), "too many failed authentication attempts"):
		default:
			checked++
		}
	}
	if checked != limit {
		t.Fatalf("%d of %d concurrent guesses reached the password check, want %d", checked, callers, limit)
	}
}
