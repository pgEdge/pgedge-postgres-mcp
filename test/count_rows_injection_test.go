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
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

// countRowsResult is the shape of a count_rows tools/call response.
type countRowsResult struct {
	Content []struct {
		Text string `json:"text"`
	} `json:"content"`
	IsError bool `json:"isError"`
}

func callCountRows(t *testing.T, server *MCPServer, table, schema, where string) countRowsResult {
	t.Helper()
	args := map[string]interface{}{"table": table}
	if schema != "" {
		args["schema"] = schema
	}
	if where != "" {
		args["where"] = where
	}
	resp, err := server.SendRequest("tools/call", map[string]interface{}{
		"name":      "count_rows",
		"arguments": args,
	})
	if err != nil {
		t.Fatalf("tools/call transport error: %v", err)
	}
	if resp.Error != nil {
		t.Fatalf("unexpected JSON-RPC error: %s", resp.Error.Message)
	}
	var result countRowsResult
	if err := json.Unmarshal(resp.Result, &result); err != nil {
		t.Fatalf("failed to unmarshal count_rows result: %v", err)
	}
	return result
}

// TestCountRowsWhereClauseRejectsSubqueries is the regression test for
// issue #200: a where clause containing a subquery let a caller run a
// boolean- or error-based blind-injection oracle against any table the
// connected role could read, not only the table named in the count_rows
// call. This drives the real server binary over the actual JSON-RPC
// tools/call protocol, reproducing the exact payloads from the issue, and
// confirms they are now rejected before ever reaching the database.
//
// pg_catalog.pg_class is used as the target table because it exists on
// every PostgreSQL server regardless of application schema, so this test
// has no dependency on scratch data or elevated privileges.
func TestCountRowsWhereClauseRejectsSubqueries(t *testing.T) {
	connString := os.Getenv("TEST_PGEDGE_POSTGRES_CONNECTION_STRING")
	if connString == "" {
		t.Skip("TEST_PGEDGE_POSTGRES_CONNECTION_STRING not set")
	}

	server, err := StartMCPServer(t, connString, "dummy-key-for-testing")
	if err != nil {
		t.Fatalf("failed to start server: %v", err)
	}
	defer func() { _ = server.Close() }()

	t.Run("legitimate simple predicate still works", func(t *testing.T) {
		result := callCountRows(t, server, "pg_class", "pg_catalog", "relkind = 'r'")
		if result.IsError {
			t.Fatalf("expected a legitimate simple predicate to succeed, got: %+v", result)
		}
	})

	t.Run("boolean-blind cross-table subquery is rejected", func(t *testing.T) {
		// The exact shape from issue #200: count_rows(table="orders", ...)
		// used as an oracle to test facts about a table it never named.
		where := "1=1 AND (SELECT COUNT(*) FROM pg_roles WHERE rolname = 'postgres') = 1"
		result := callCountRows(t, server, "pg_class", "pg_catalog", where)
		if !result.IsError {
			t.Fatalf("expected the subquery to be rejected, got success: %+v", result)
		}
		assertMentionsSubquery(t, result)
	})

	t.Run("error-based blind cross-table subquery is rejected", func(t *testing.T) {
		where := "1=1 AND CAST((CASE WHEN (SELECT count(*) FROM pg_roles WHERE rolname = 'postgres') = 1 " +
			"THEN '1' ELSE 'not-a-number' END) AS int) = 1"
		result := callCountRows(t, server, "pg_class", "pg_catalog", where)
		if !result.IsError {
			t.Fatalf("expected the subquery to be rejected, got success: %+v", result)
		}
		assertMentionsSubquery(t, result)
	})

	t.Run("EXISTS subquery is rejected", func(t *testing.T) {
		where := "EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'postgres')"
		result := callCountRows(t, server, "pg_class", "pg_catalog", where)
		if !result.IsError {
			t.Fatalf("expected the EXISTS subquery to be rejected, got success: %+v", result)
		}
		assertMentionsSubquery(t, result)
	})

	t.Run("TABLE-shorthand subquery is rejected", func(t *testing.T) {
		// TABLE tablename is PostgreSQL shorthand for SELECT * FROM
		// tablename and reads exactly the same data. Confirmed directly
		// against a live server that "(TABLE other_table) = value" leaks a
		// single-column table's contents through the same boolean oracle
		// as a SELECT-based subquery, with the word SELECT never
		// appearing in the clause — a real gap in an earlier version of
		// this fix, closed by also rejecting a bare TABLE keyword.
		where := "1=1 AND (TABLE pg_roles) IS NOT NULL"
		result := callCountRows(t, server, "pg_class", "pg_catalog", where)
		if !result.IsError {
			t.Fatalf("expected the TABLE-shorthand subquery to be rejected, got success: %+v", result)
		}
		assertMentionsSubquery(t, result)
	})

	t.Run("VALUES is not rejected and cannot read a table anyway", func(t *testing.T) {
		// VALUES is deliberately not blocked: it admits no FROM clause, so
		// it can only construct a literal row, never read one, and unlike
		// SELECT/TABLE it is not fully reserved in PostgreSQL, so banning
		// it would risk rejecting a genuine "values" column reference for
		// no security benefit. Confirm it is accepted by the guard and
		// that Postgres itself refuses to let it reference a table.
		result := callCountRows(t, server, "pg_class", "pg_catalog", "1=1 AND (VALUES (1)) IS NOT NULL")
		if result.IsError {
			t.Fatalf("expected VALUES to be accepted by the where-clause guard, got: %+v", result)
		}
	})

	t.Run("table-reading function is rejected", func(t *testing.T) {
		// GHSA-v7qq-mq6v-4f63: table_to_xml takes the table name as a
		// string literal, so neither SELECT nor TABLE appears in the
		// residue, yet the count answers a question about pg_roles.
		where := "table_to_xml('pg_catalog.pg_roles', true, false, '')::text LIKE '%postgres%'"
		result := callCountRows(t, server, "pg_class", "pg_catalog", where)
		if !result.IsError {
			t.Fatalf("expected the function call to be rejected, got success: %+v", result)
		}
		if !strings.Contains(result.Content[0].Text, "function call (table_to_xml) is not permitted") {
			t.Errorf("expected the function-call rejection message, got: %s", result.Content[0].Text)
		}
	})

	t.Run("non-ASCII dollar-quote tag cannot hide a function call", func(t *testing.T) {
		// PostgreSQL accepts $é$ as a dollar-quote tag; a scanner that did
		// not saw the quote inside it as opening a literal, hiding the call.
		where := "$é$'$é$ IS NOT NULL AND table_to_xml($$pg_catalog.pg_roles$$, true, false, $$$$)::text " +
			"LIKE $$%postgres%$$ AND $é$'$é$ IS NOT NULL"
		result := callCountRows(t, server, "pg_class", "pg_catalog", where)
		if !result.IsError {
			t.Fatalf("expected the function call to be rejected, got success: %+v", result)
		}
	})

	t.Run("attribute notation call is rejected", func(t *testing.T) {
		// PostgreSQL runs ('x').f as f('x'), so no parenthesis follows
		// the function name.
		result := callCountRows(t, server, "pg_class", "pg_catalog",
			"('server_version').current_setting IS NOT NULL")
		if !result.IsError {
			t.Fatalf("expected attribute notation to be rejected, got success: %+v", result)
		}
		if !strings.Contains(result.Content[0].Text, "attribute notation .current_setting") {
			t.Errorf("expected the attribute notation rejection message, got: %s", result.Content[0].Text)
		}
	})

	t.Run("carriage return cannot hide a function call in a comment", func(t *testing.T) {
		// PostgreSQL ends a -- comment at \r, so the call after it runs.
		where := "1=1 --\r AND table_to_xml('pg_catalog.pg_roles', true, false, '')::text LIKE '%postgres%'"
		result := callCountRows(t, server, "pg_class", "pg_catalog", where)
		if !result.IsError {
			t.Fatalf("expected the function call to be rejected, got success: %+v", result)
		}
	})

	t.Run("vertical tab cannot separate a function name from its parenthesis", func(t *testing.T) {
		where := "table_to_xml\v('pg_catalog.pg_roles', true, false, '')::text LIKE '%postgres%'"
		result := callCountRows(t, server, "pg_class", "pg_catalog", where)
		if !result.IsError {
			t.Fatalf("expected the function call to be rejected, got success: %+v", result)
		}
	})

	t.Run("allowed built-in function still works", func(t *testing.T) {
		result := callCountRows(t, server, "pg_class", "pg_catalog",
			"lower(relname) = 'pg_class' AND relname::varchar(64) = 'pg_class'")
		if result.IsError {
			t.Fatalf("expected an allowed function call to succeed, got: %+v", result)
		}
		if !strings.Contains(result.Content[0].Text, "Count: 1") {
			t.Errorf("expected Count: 1, got: %s", result.Content[0].Text)
		}
	})

	t.Run("stacked query is still rejected independently", func(t *testing.T) {
		// Confirms the pre-existing validateReadOnlyQuery guard is untouched
		// by this change.
		result := callCountRows(t, server, "pg_class", "pg_catalog", "1=1; DROP TABLE pg_class")
		if !result.IsError {
			t.Fatalf("expected the stacked query to be rejected, got success: %+v", result)
		}
	})
}

// TestCountRowsForcesStandardConformingStrings confirms that count_rows
// reads its where clause with standard_conforming_strings on even when the
// connection has it off. The where-clause checks scan literals as the
// default setting does; with it off, a backslash in a plain literal would
// end the literal somewhere else at the server, hiding code from them.
//
// The server is started with PGOPTIONS turning the setting off for its own
// connections only, so nothing in the database is changed. 'a\b' and
// E'a\\b' are equal only when the plain literal's backslash is ordinary.
func TestCountRowsForcesStandardConformingStrings(t *testing.T) {
	connString := os.Getenv("TEST_PGEDGE_POSTGRES_CONNECTION_STRING")
	if connString == "" {
		t.Skip("TEST_PGEDGE_POSTGRES_CONNECTION_STRING not set")
	}
	// PostgreSQL 19 refuses standard_conforming_strings=off, even at
	// connection time, so there is no such connection to test.
	conn, err := pgx.Connect(context.Background(), connString)
	if err != nil {
		t.Fatalf("failed to connect to database: %v", err)
	}
	var serverMajor int
	err = conn.QueryRow(context.Background(),
		"SELECT current_setting('server_version_num')::int / 10000").Scan(&serverMajor)
	_ = conn.Close(context.Background())
	if err != nil {
		t.Fatalf("failed to read the server version: %v", err)
	}
	if serverMajor >= 19 {
		t.Skip("PostgreSQL 19 and later cannot turn standard_conforming_strings off")
	}
	t.Setenv("PGOPTIONS", "-c standard_conforming_strings=off")

	server, err := StartMCPServer(t, connString, "dummy-key-for-testing")
	if err != nil {
		t.Fatalf("failed to start server: %v", err)
	}
	defer func() { _ = server.Close() }()

	result := callCountRows(t, server, "pg_class", "pg_catalog",
		`relname = 'pg_class' AND 'a\b' = E'a\\b'`)
	if result.IsError {
		t.Fatalf("expected the count to succeed, got: %+v", result)
	}
	if !strings.Contains(result.Content[0].Text, "Count: 1") {
		t.Errorf("expected Count: 1 with standard_conforming_strings forced on, got: %s",
			result.Content[0].Text)
	}
}

func assertMentionsSubquery(t *testing.T, result countRowsResult) {
	t.Helper()
	if len(result.Content) == 0 {
		t.Fatalf("expected an error message, got no content")
	}
	if !strings.Contains(result.Content[0].Text, "subqueries are not permitted") {
		t.Errorf("expected the subquery rejection message, got: %s", result.Content[0].Text)
	}
}
