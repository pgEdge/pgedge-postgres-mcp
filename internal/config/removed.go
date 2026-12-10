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
	"fmt"
	"sort"

	"gopkg.in/yaml.v3"
)

// UpgradeGuideURL is the documentation page that explains what was removed
// in 2.0.0 and what to change in an existing configuration.
const UpgradeGuideURL = "https://docs.pgedge.com/pgedge-postgres-mcp-server/v2-0-0/guide/upgrading-2.0/"

// passwordLoginEnvVar is the environment variable that used to enable the
// password_login authentication method.
const passwordLoginEnvVar = "PGEDGE_AUTH_METHOD_PASSWORD_LOGIN"

// removedEnvVars lists the environment variables that the 2.0.0 server no
// longer reads. Variables that the embedding providers still use
// (PGEDGE_OPENAI_API_KEY, OPENAI_API_KEY, PGEDGE_GEMINI_API_KEY,
// GEMINI_API_KEY and PGEDGE_OLLAMA_URL) are deliberately absent. So is
// ANTHROPIC_API_KEY: like OPENAI_API_KEY, it is a provider's generic name
// that other tools set too, and Claude Code usually has it in the
// environment of every stdio server it launches, so warning about it
// would only be noise. PGEDGE_ANTHROPIC_API_KEY is specific to this
// server and stays.
var removedEnvVars = []string{
	"PGEDGE_ANTHROPIC_API_KEY",
	"PGEDGE_ANTHROPIC_BASE_URL",
	"PGEDGE_GEMINI_BASE_URL",
	"PGEDGE_LLM_ENABLED",
	"PGEDGE_LLM_LOG_LEVEL",
	"PGEDGE_LLM_MAX_TOKENS",
	"PGEDGE_LLM_MODEL",
	"PGEDGE_LLM_PER_ATTEMPT_TIMEOUT",
	"PGEDGE_LLM_PROVIDER",
	"PGEDGE_LLM_TEMPERATURE",
	"PGEDGE_OPENAI_BASE_URL",
	passwordLoginEnvVar,
}

// removedWarning builds the warning text for one removed item. The text
// names the item only; a setting's value must never appear in it, as it
// may be a secret.
func removedWarning(item string) string {
	return fmt.Sprintf("%s is no longer supported as of 2.0.0 and is ignored; see %s",
		item, UpgradeGuideURL)
}

// parseRawYAML decodes a configuration document into a generic map. A
// document that does not parse, or is empty, yields nil; the real loader
// reports parse errors separately.
func parseRawYAML(rawYAML []byte) map[string]any {
	var doc map[string]any
	if err := yaml.Unmarshal(rawYAML, &doc); err != nil {
		return nil
	}
	return doc
}

// lookupYAMLPath reports whether the nested key path exists in doc.
func lookupYAMLPath(doc map[string]any, path ...string) bool {
	cur := doc
	for i, key := range path {
		v, ok := cur[key]
		if !ok {
			return false
		}
		if i == len(path)-1 {
			return true
		}
		next, ok := v.(map[string]any)
		if !ok {
			return false
		}
		cur = next
	}
	return false
}

// removedSettings returns one warning for each setting that 2.0.0 no longer
// supports: removed YAML keys first, then removed environment variables in
// sorted order. It returns nil when nothing stale is found.
func removedSettings(rawYAML []byte, getenv func(string) string) []string {
	var warnings []string

	doc := parseRawYAML(rawYAML)
	if lookupYAMLPath(doc, "llm") {
		warnings = append(warnings, removedWarning("the llm configuration section"))
	}
	if lookupYAMLPath(doc, "http", "auth", "methods", "password_login") {
		warnings = append(warnings, removedWarning("http.auth.methods.password_login"))
	}

	names := append([]string(nil), removedEnvVars...)
	sort.Strings(names)
	for _, name := range names {
		if getenv(name) != "" {
			warnings = append(warnings, removedWarning("environment variable "+name))
		}
	}
	return warnings
}

// UnusedUsersWarning returns a warning when the user store holds accounts
// that nothing can sign in with. In 1.x those users logged in through the
// password_login method, which was on by default and so rarely appears in
// a configuration; in 2.0.0 the user store serves only OAuth. Without the
// warning, such a configuration starts cleanly and every request is
// answered with 401. Refusing to start would be wrong, as API tokens may
// still be added to the watched token file later. It returns "" when no
// warning applies.
func UnusedUsersWarning(a *AuthConfig, httpEnabled bool, userCount int) string {
	if !httpEnabled || !a.Enabled || userCount == 0 || a.OAuthActive() {
		return ""
	}
	return fmt.Sprintf("the user file holds %d user(s), but password login was removed in 2.0.0 and users can now sign in only through OAuth, which is not active; configure http.auth.oauth or use API tokens, see %s",
		userCount, UpgradeGuideURL)
}
