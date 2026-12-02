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
	"sort"
	"testing"

	"pgedge-postgres-mcp/internal/config"
	"pgedge-postgres-mcp/internal/database"
	"pgedge-postgres-mcp/internal/definitions"
	"pgedge-postgres-mcp/internal/mcp"
	"pgedge-postgres-mcp/internal/resources"
)

// hints renders a tool's annotations as readOnly, destructive, idempotent
// and openWorld, each "true", "false" or "unset", so that tests can compare
// them as one value.
type hints struct {
	readOnly, destructive, idempotent, openWorld string
}

func hintOf(b *bool) string {
	switch {
	case b == nil:
		return "unset"
	case *b:
		return "true"
	default:
		return "false"
	}
}

func hintsOf(a *mcp.ToolAnnotations) hints {
	return hints{
		readOnly:    hintOf(a.ReadOnlyHint),
		destructive: hintOf(a.DestructiveHint),
		idempotent:  hintOf(a.IdempotentHint),
		openWorld:   hintOf(a.OpenWorldHint),
	}
}

var (
	closedReadOnly = hints{"true", "unset", "unset", "false"}
	openReadOnly   = hints{"true", "unset", "unset", "true"}
	closedWrite    = hints{"false", "true", "unset", "false"}
	sessionState   = hints{"false", "false", "true", "false"}
)

// newAnnotationTestProvider returns a provider with every built-in tool
// enabled, including those that are off by default, plus one custom SQL tool.
func newAnnotationTestProvider(t *testing.T) *ContextAwareProvider {
	t.Helper()

	enabled := true
	cfg := &config.Config{}
	cfg.Builtins.Tools.LLMConnectionSelection = &enabled
	cfg.Knowledgebase.Enabled = true
	cfg.Knowledgebase.DatabasePath = "unused.db"

	clientManager := database.NewClientManagerWithConfig(nil)
	t.Cleanup(func() { _ = clientManager.CloseAll() })
	resourceReg := resources.NewContextAwareRegistry(clientManager, false, nil, cfg)
	provider := NewContextAwareProvider(clientManager, resourceReg, false, nil,
		cfg, nil, "", nil, 0, nil)

	if err := provider.RegisterCustomTool(definitions.ToolDefinition{
		Name: "custom_update",
		Type: "sql",
		SQL:  "UPDATE t SET x = 1",
	}); err != nil {
		t.Fatalf("RegisterCustomTool: %v", err)
	}
	return provider
}

// TestRegisteredToolAnnotations checks the annotations on every tool the
// provider registers, rather than on a hand-picked list of constructors, so
// that a tool added later without annotations fails here. That matters
// because the chat clients treat a tool with no readOnlyHint as read-only and
// never ask before running it.
func TestRegisteredToolAnnotations(t *testing.T) {
	t.Parallel()

	provider := newAnnotationTestProvider(t)

	writeClient := database.NewClient(&config.NamedDatabaseConfig{
		Name:        "writable",
		AllowWrites: true,
	})

	// The tools a client sees depend on whether the current database allows
	// writes, so check the list both without a database and with a writable
	// one.
	tests := []struct {
		name  string
		tools []mcp.Tool
		want  map[string]hints
	}{
		{
			name:  "no database",
			tools: provider.List(),
			want: map[string]hints{
				"read_resource":              closedReadOnly,
				"generate_embedding":         openReadOnly,
				"search_knowledgebase":       openReadOnly,
				"list_database_connections":  closedReadOnly,
				"select_database_connection": sessionState,
				"query_database":             closedReadOnly,
				"get_schema_info":            closedReadOnly,
				"similarity_search":          openReadOnly,
				"execute_explain":            closedReadOnly,
				"count_rows":                 closedReadOnly,
				"custom_update":              closedReadOnly,
			},
		},
		{
			name:  "writable database",
			tools: provider.getOrCreateRegistryForClient(writeClient).List(),
			want: map[string]hints{
				"read_resource":              closedReadOnly,
				"generate_embedding":         openReadOnly,
				"search_knowledgebase":       openReadOnly,
				"list_database_connections":  closedReadOnly,
				"select_database_connection": sessionState,
				"query_database":             closedWrite,
				"get_schema_info":            closedReadOnly,
				"similarity_search":          openReadOnly,
				"execute_explain":            closedReadOnly,
				"count_rows":                 closedReadOnly,
				"custom_update":              closedWrite,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			seen := make([]string, 0, len(tt.tools))
			for _, tool := range tt.tools {
				seen = append(seen, tool.Name)
				if tool.Annotations == nil {
					t.Errorf("%s: tool has no annotations", tool.Name)
					continue
				}
				if tool.Annotations.ReadOnlyHint == nil {
					t.Errorf("%s: readOnlyHint is not set", tool.Name)
				}
				want, ok := tt.want[tool.Name]
				if !ok {
					t.Errorf("%s: registered tool has no expected annotations in this test", tool.Name)
					continue
				}
				if got := hintsOf(tool.Annotations); got != want {
					t.Errorf("%s: annotations = %+v, want %+v", tool.Name, got, want)
				}
			}

			if len(seen) != len(tt.want) {
				sort.Strings(seen)
				t.Errorf("registered tools = %v, want the %d tools listed in this test",
					seen, len(tt.want))
			}
		})
	}
}
