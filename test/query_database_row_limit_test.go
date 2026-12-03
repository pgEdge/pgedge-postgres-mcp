/*-------------------------------------------------------------------------
 *
 * pgEdge Natural Language Agent
 *
 * Copyright (c) 2025 - 2026, pgEdge, Inc.
 * This software is released under The PostgreSQL License
 *
 *-------------------------------------------------------------------------
 */

package test

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// TestQueryDatabaseRowLimitSurvivesTrailingComment is the regression test
// for GHSA-g9qg-3xh4-q98g: a query ending in a "--" comment turned the LIMIT
// and OFFSET that query_database appends, and the closing parenthesis of its
// row-cap wrapper, into part of the comment, so PostgreSQL read every row.
// This drives the real server binary over JSON-RPC tools/call against a real
// PostgreSQL, so the handler wiring is covered and not only the string
// builder.
//
// The handler discards rows beyond the limit before replying, so the row
// count in the reply alone cannot show how many rows PostgreSQL produced.
// Each query therefore carries a guard column that divides by zero on the
// first row past the number the limit should let PostgreSQL produce. LIMIT
// stops pulling rows once it has enough, so the guard is never evaluated
// when the limit holds, and the whole query fails when it does not. No
// database objects are created.
func TestQueryDatabaseRowLimitSurvivesTrailingComment(t *testing.T) {
	connString := os.Getenv("TEST_PGEDGE_POSTGRES_CONNECTION_STRING")
	if connString == "" {
		t.Skip("TEST_PGEDGE_POSTGRES_CONNECTION_STRING not set")
	}

	server, err := StartMCPServer(t, connString, "dummy-key-for-testing")
	if err != nil {
		t.Fatalf("failed to start server: %v", err)
	}
	defer func() { _ = server.Close() }()

	tests := []struct {
		name      string
		query     string
		limit     int
		offset    int
		wantError string
		wantText  string
	}{
		{
			// limit 10 fetches 11 rows; the guard fails on row 12.
			name:     "appended LIMIT",
			query:    "SELECT g, 1 / (12 - g) AS guard FROM generate_series(1, 5000) AS g -- x",
			limit:    10,
			wantText: "Results (10 rows shown, more available",
		},
		{
			name:     "appended LIMIT after a semicolon",
			query:    "SELECT g, 1 / (12 - g) AS guard FROM generate_series(1, 5000) AS g; -- x",
			limit:    10,
			wantText: "Results (10 rows shown, more available",
		},
		{
			// OFFSET 100 LIMIT 11 reads 111 rows; the guard fails on 112.
			name:     "appended LIMIT and OFFSET",
			query:    "SELECT g, 1 / (112 - g) AS guard FROM generate_series(1, 5000) AS g -- x",
			limit:    10,
			offset:   100,
			wantText: "Results (rows 101-110, more available",
		},
		{
			// The caller's own LIMIT is capped by the wrapper at 1001
			// rows; the guard fails on row 1002.
			name:     "caller's LIMIT capped by the wrapper",
			query:    "SELECT g, 1 / (1002 - g) AS guard FROM generate_series(1, 5000) AS g LIMIT 3000 -- x",
			limit:    10,
			wantText: "Results (1000 rows shown, more available",
		},
		{
			// Closing the wrapper's subquery early and hiding its real
			// closing parenthesis and LIMIT in the comment once read all
			// 5000 rows; now the parenthesis is unbalanced.
			name:      "caller closing the wrapper early",
			query:     "SELECT 1 AS one LIMIT 1) AS a CROSS JOIN generate_series(1, 5000) AS g -- x",
			limit:     10,
			wantError: "syntax error",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			args := map[string]interface{}{
				"query": tt.query,
				"limit": tt.limit,
			}
			if tt.offset > 0 {
				args["offset"] = tt.offset
			}
			resp, err := server.SendRequest("tools/call", map[string]interface{}{
				"name":      "query_database",
				"arguments": args,
			})
			if err != nil {
				t.Fatalf("tools/call transport error: %v", err)
			}
			if resp.Error != nil {
				t.Fatalf("unexpected JSON-RPC error: %s", resp.Error.Message)
			}
			var result struct {
				Content []struct {
					Text string `json:"text"`
				} `json:"content"`
				IsError bool `json:"isError"`
			}
			if err := json.Unmarshal(resp.Result, &result); err != nil {
				t.Fatalf("failed to unmarshal query_database result: %v", err)
			}
			if len(result.Content) == 0 {
				t.Fatalf("expected content in the result, got none")
			}
			text := result.Content[0].Text

			if tt.wantError != "" {
				if !result.IsError {
					t.Fatalf("expected an error containing %q, got success:\n%s", tt.wantError, text)
				}
				if !strings.Contains(text, tt.wantError) {
					t.Fatalf("expected an error containing %q, got:\n%s", tt.wantError, text)
				}
				return
			}

			if result.IsError {
				t.Fatalf("expected success, got error (the limit did not hold if this is a division by zero):\n%s", text)
			}
			if !strings.Contains(text, tt.wantText) {
				t.Errorf("expected the reply to contain %q, got:\n%s", tt.wantText, text)
			}
		})
	}
}
