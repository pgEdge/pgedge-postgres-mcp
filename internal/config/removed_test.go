/*-------------------------------------------------------------------------
 *
 * pgEdge Natural Language Agent
 *
 * Copyright (c) 2025 - 2026, pgEdge, Inc.
 * This software is released under The PostgreSQL License
 *
 *-------------------------------------------------------------------------
 */

package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRemovedSettings(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		yaml     string
		env      map[string]string
		wantSubs [][]string // one set of required substrings per warning
		secrets  []string   // must appear in no warning
	}{
		{name: "nothing set"},
		{
			name: "llm section",
			yaml: "llm:\n  provider: anthropic\n  anthropic_api_key: sk-secret-0001\n",
			wantSubs: [][]string{
				{"llm", "2.0.0", UpgradeGuideURL},
			},
			secrets: []string{"sk-secret-0001"},
		},
		{
			name: "password_login key",
			yaml: "http:\n  auth:\n    methods:\n      password_login: true\n",
			wantSubs: [][]string{
				{"http.auth.methods.password_login", "2.0.0", UpgradeGuideURL},
			},
		},
		{
			name: "yaml keys precede env vars",
			yaml: "llm:\n  provider: openai\nhttp:\n  auth:\n    methods:\n      password_login: false\n",
			env:  map[string]string{"PGEDGE_LLM_MODEL": "model-secret-0002"},
			wantSubs: [][]string{
				{"llm configuration section"},
				{"http.auth.methods.password_login"},
				{"PGEDGE_LLM_MODEL"},
			},
			secrets: []string{"model-secret-0002"},
		},
		{
			name: "removed env vars, sorted",
			env: map[string]string{
				"PGEDGE_LLM_PROVIDER":               "value-aaa-0003",
				"PGEDGE_ANTHROPIC_API_KEY":          "value-bbb-0004",
				"PGEDGE_AUTH_METHOD_PASSWORD_LOGIN": "value-ccc-0005",
				"PGEDGE_LLM_LOG_LEVEL":              "value-ddd-0006",
			},
			wantSubs: [][]string{
				{"PGEDGE_ANTHROPIC_API_KEY", UpgradeGuideURL},
				{"PGEDGE_AUTH_METHOD_PASSWORD_LOGIN"},
				{"PGEDGE_LLM_LOG_LEVEL"},
				{"PGEDGE_LLM_PROVIDER"},
			},
			secrets: []string{"value-aaa-0003", "value-bbb-0004", "value-ccc-0005", "value-ddd-0006"},
		},
		{
			name: "empty env value is not set",
			env:  map[string]string{"PGEDGE_LLM_PROVIDER": ""},
		},
		{
			name: "embedding and generic provider variables do not warn",
			env: map[string]string{
				"ANTHROPIC_API_KEY":                "x",
				"PGEDGE_OPENAI_EMBEDDING_BASE_URL": "x",
				"PGEDGE_OPENAI_API_KEY":            "x",
				"OPENAI_API_KEY":                   "x",
				"PGEDGE_GEMINI_API_KEY":            "x",
				"GEMINI_API_KEY":                   "x",
				"PGEDGE_OLLAMA_URL":                "x",
			},
		},
		{name: "unparseable yaml is left to the loader", yaml: "llm: [unterminated"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := removedSettings([]byte(tc.yaml), func(k string) string { return tc.env[k] })

			if len(got) != len(tc.wantSubs) {
				t.Fatalf("got %d warnings, want %d: %q", len(got), len(tc.wantSubs), got)
			}
			if len(tc.wantSubs) == 0 && got != nil {
				t.Errorf("want nil, got %q", got)
			}
			for i, subs := range tc.wantSubs {
				for _, s := range subs {
					if !strings.Contains(got[i], s) {
						t.Errorf("warning %d %q does not contain %q", i, got[i], s)
					}
				}
			}
			for _, w := range got {
				for _, s := range tc.secrets {
					if strings.Contains(w, s) {
						t.Errorf("warning %q leaks %q", w, s)
					}
				}
			}
		})
	}
}

func TestUnusedUsersWarning(t *testing.T) {
	t.Parallel()

	off := false
	tests := []struct {
		name        string
		httpEnabled bool
		auth        AuthConfig
		users       int
		want        bool
	}{
		{name: "1.x password login config", httpEnabled: true, auth: AuthConfig{Enabled: true}, users: 2, want: true},
		{name: "api tokens disabled", httpEnabled: true, auth: AuthConfig{Enabled: true, Methods: AuthMethodsConfig{APITokens: &off}}, users: 1, want: true},
		{name: "no users", httpEnabled: true, auth: AuthConfig{Enabled: true}, users: 0},
		{name: "stdio only", httpEnabled: false, auth: AuthConfig{Enabled: true}, users: 2},
		{name: "auth disabled", httpEnabled: true, auth: AuthConfig{}, users: 2},
		{name: "oauth active", httpEnabled: true, auth: AuthConfig{Enabled: true, OAuth: OAuthConfig{Issuer: "https://mcp.example.com"}}, users: 2},
		{name: "oauth method off despite issuer", httpEnabled: true, auth: AuthConfig{Enabled: true, Methods: AuthMethodsConfig{OAuth: &off}, OAuth: OAuthConfig{Issuer: "https://mcp.example.com"}}, users: 2, want: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := UnusedUsersWarning(&tc.auth, tc.httpEnabled, tc.users)
			if !tc.want {
				if got != "" {
					t.Errorf("want no warning, got %q", got)
				}
				return
			}
			for _, s := range []string{"password login", "2.0.0", "OAuth", UpgradeGuideURL} {
				if !strings.Contains(got, s) {
					t.Errorf("warning %q does not contain %q", got, s)
				}
			}
		})
	}
}

// writePasswordLoginConfig writes a config with auth enabled and the given
// extra lines under http.auth.methods, returning its path.
func writePasswordLoginConfig(t *testing.T, methods string) string {
	t.Helper()
	content := `
http:
    enabled: true
    auth:
        enabled: true
        methods:
` + methods
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatalf("failed to write config file: %v", err)
	}
	return path
}

func TestLoadConfig_PasswordLoginOnlyRefuses(t *testing.T) {
	t.Setenv("PGEDGE_AUTH_METHOD_PASSWORD_LOGIN", "")
	t.Setenv("PGEDGE_AUTH_METHOD_API_TOKENS", "")
	t.Setenv("PGEDGE_AUTH_METHOD_OAUTH", "")

	path := writePasswordLoginConfig(t, "            api_tokens: false\n            password_login: true\n")
	_, err := LoadConfig(path, CLIFlags{ConfigFileSet: true, ConfigFile: path})
	if err == nil {
		t.Fatal("expected an error when password_login was the only method")
	}
	for _, s := range []string{"password_login", UpgradeGuideURL} {
		if !strings.Contains(err.Error(), s) {
			t.Errorf("error %q does not mention %q", err, s)
		}
	}
}

func TestLoadConfig_PasswordLoginViaEnvRefuses(t *testing.T) {
	t.Setenv("PGEDGE_AUTH_METHOD_PASSWORD_LOGIN", "true")
	t.Setenv("PGEDGE_AUTH_METHOD_API_TOKENS", "false")
	t.Setenv("PGEDGE_AUTH_METHOD_OAUTH", "")

	path := writePasswordLoginConfig(t, "            oauth: false\n")
	_, err := LoadConfig(path, CLIFlags{ConfigFileSet: true, ConfigFile: path})
	if err == nil || !strings.Contains(err.Error(), UpgradeGuideURL) {
		t.Fatalf("expected an error pointing at the upgrade guide, got %v", err)
	}
}

func TestLoadConfig_NoUsableMethodAlwaysCarriesRemovalNote(t *testing.T) {
	t.Setenv("PGEDGE_AUTH_METHOD_PASSWORD_LOGIN", "")
	t.Setenv("PGEDGE_AUTH_METHOD_API_TOKENS", "")
	t.Setenv("PGEDGE_AUTH_METHOD_OAUTH", "")

	// password_login was on by default in 1.x, so the note is needed even
	// when the configuration never mentions it.
	path := writePasswordLoginConfig(t, "            api_tokens: false\n")
	_, err := LoadConfig(path, CLIFlags{ConfigFileSet: true, ConfigFile: path})
	if err == nil {
		t.Fatal("expected an error when no method is usable")
	}
	for _, s := range []string{"password_login", UpgradeGuideURL} {
		if !strings.Contains(err.Error(), s) {
			t.Errorf("error %q does not mention %q", err, s)
		}
	}
}

func TestLoadConfig_PasswordLoginWarnsOnly(t *testing.T) {
	t.Setenv("PGEDGE_AUTH_METHOD_PASSWORD_LOGIN", "")
	t.Setenv("PGEDGE_AUTH_METHOD_API_TOKENS", "")
	t.Setenv("PGEDGE_AUTH_METHOD_OAUTH", "")

	path := writePasswordLoginConfig(t, "            password_login: true\n")
	cfg, err := LoadConfig(path, CLIFlags{ConfigFileSet: true, ConfigFile: path})
	if err != nil {
		t.Fatalf("api tokens are on by default, so this should load: %v", err)
	}
	found := false
	for _, w := range cfg.Warnings {
		if strings.Contains(w, "http.auth.methods.password_login") {
			found = true
		}
	}
	if !found {
		t.Errorf("expected a password_login warning, got %q", cfg.Warnings)
	}
}

func TestLoadConfig_EnvWarningsWithoutConfigFile(t *testing.T) {
	// Clear every removed variable first, so one exported in the
	// developer's or CI's shell does not add a warning of its own.
	for _, name := range removedEnvVars {
		t.Setenv(name, "")
	}
	t.Setenv("PGEDGE_LLM_PROVIDER", "value-eee-0007")

	cfg, err := LoadConfig("", CLIFlags{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(cfg.Warnings) != 1 || !strings.Contains(cfg.Warnings[0], "PGEDGE_LLM_PROVIDER") {
		t.Errorf("expected one PGEDGE_LLM_PROVIDER warning, got %q", cfg.Warnings)
	}
}
