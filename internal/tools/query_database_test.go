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
	"fmt"
	"math"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"pgedge-postgres-mcp/internal/database"
)

func TestFormatTSVValue(t *testing.T) {
	tests := []struct {
		name     string
		input    interface{}
		expected string
	}{
		{
			name:     "nil value",
			input:    nil,
			expected: `\N`,
		},
		{
			name:     "string value",
			input:    "hello",
			expected: "hello",
		},
		{
			name:     "string with tab",
			input:    "hello\tworld",
			expected: "hello\\tworld",
		},
		{
			name:     "string with newline",
			input:    "hello\nworld",
			expected: "hello\\nworld",
		},
		{
			name:     "string with carriage return",
			input:    "hello\rworld",
			expected: "hello\\rworld",
		},
		{
			name:     "string with multiple special chars",
			input:    "a\tb\nc\rd",
			expected: "a\\tb\\nc\\rd",
		},
		{
			name:     "integer",
			input:    42,
			expected: "42",
		},
		{
			name:     "int64",
			input:    int64(9223372036854775807),
			expected: "9223372036854775807",
		},
		{
			name:     "float64",
			input:    3.14159,
			expected: "3.14159",
		},
		{
			name:     "bool true",
			input:    true,
			expected: "true",
		},
		{
			name:     "bool false",
			input:    false,
			expected: "false",
		},
		{
			name:     "byte slice",
			input:    []byte("bytes"),
			expected: "bytes",
		},
		{
			name:     "array",
			input:    []interface{}{"a", "b", "c"},
			expected: `["a","b","c"]`,
		},
		{
			name:     "map",
			input:    map[string]interface{}{"key": "value"},
			expected: `{"key":"value"}`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := FormatTSVValue(tt.input)
			if result != tt.expected {
				t.Errorf("FormatTSVValue(%v) = %q, want %q", tt.input, result, tt.expected)
			}
		})
	}
}

func TestFormatTSVValue_Time(t *testing.T) {
	// Test time formatting separately since we need to construct a specific time
	testTime := time.Date(2024, 6, 15, 10, 30, 0, 0, time.UTC)
	result := FormatTSVValue(testTime)
	expected := "2024-06-15 10:30:00+00"
	if result != expected {
		t.Errorf("FormatTSVValue(time) = %q, want %q", result, expected)
	}
}

// TestQueryTypeDetection tests the logic for detecting query types
// This verifies the fix for DDL/DML silent failure bug where Query() was
// used instead of Exec() for non-row-returning statements
func TestQueryTypeDetection(t *testing.T) {
	tests := []struct {
		name          string
		query         string
		isSelectQuery bool
		isDDLQuery    bool
		isDMLQuery    bool
		hasReturning  bool
		expectsRows   bool // true = use Query(), false = use Exec()
	}{
		// SELECT queries - should return rows
		{
			name:          "simple SELECT",
			query:         "SELECT * FROM users",
			isSelectQuery: true,
			expectsRows:   true,
		},
		{
			name:          "SELECT with WHERE",
			query:         "SELECT id, name FROM users WHERE active = true",
			isSelectQuery: true,
			expectsRows:   true,
		},
		{
			name:          "WITH CTE query",
			query:         "WITH active_users AS (SELECT * FROM users) SELECT * FROM active_users",
			isSelectQuery: true,
			expectsRows:   true,
		},
		{
			name:          "TABLE command",
			query:         "TABLE users",
			isSelectQuery: true,
			expectsRows:   true,
		},
		{
			name:          "VALUES expression",
			query:         "VALUES (1, 'a'), (2, 'b')",
			isSelectQuery: true,
			expectsRows:   true,
		},

		// DDL queries - should NOT return rows, use Exec()
		{
			name:        "CREATE SCHEMA",
			query:       "CREATE SCHEMA test",
			isDDLQuery:  true,
			expectsRows: false,
		},
		{
			name:        "CREATE TABLE",
			query:       "CREATE TABLE test (id int)",
			isDDLQuery:  true,
			expectsRows: false,
		},
		{
			name:        "DROP TABLE",
			query:       "DROP TABLE test",
			isDDLQuery:  true,
			expectsRows: false,
		},
		{
			name:        "ALTER TABLE",
			query:       "ALTER TABLE users ADD COLUMN email text",
			isDDLQuery:  true,
			expectsRows: false,
		},
		{
			name:        "TRUNCATE",
			query:       "TRUNCATE TABLE logs",
			isDDLQuery:  true,
			expectsRows: false,
		},

		// DML without RETURNING - should NOT return rows, use Exec()
		{
			name:        "simple INSERT",
			query:       "INSERT INTO users (name) VALUES ('test')",
			isDMLQuery:  true,
			expectsRows: false,
		},
		{
			name:        "INSERT with SELECT",
			query:       "INSERT INTO users_backup SELECT * FROM users",
			isDMLQuery:  true,
			expectsRows: false,
		},
		{
			name:        "simple UPDATE",
			query:       "UPDATE users SET active = false WHERE id = 1",
			isDMLQuery:  true,
			expectsRows: false,
		},
		{
			name:        "simple DELETE",
			query:       "DELETE FROM users WHERE id = 1",
			isDMLQuery:  true,
			expectsRows: false,
		},

		// DML with RETURNING - SHOULD return rows, use Query()
		{
			name:         "INSERT with RETURNING",
			query:        "INSERT INTO users (name) VALUES ('test') RETURNING id",
			isDMLQuery:   true,
			hasReturning: true,
			expectsRows:  true,
		},
		{
			name:         "UPDATE with RETURNING",
			query:        "UPDATE users SET active = false RETURNING id, name",
			isDMLQuery:   true,
			hasReturning: true,
			expectsRows:  true,
		},
		{
			name:         "DELETE with RETURNING",
			query:        "DELETE FROM users WHERE id = 1 RETURNING *",
			isDMLQuery:   true,
			hasReturning: true,
			expectsRows:  true,
		},

		// Leading noise that must not defeat classification (issue #275)
		{
			name:          "leading line comment before SELECT",
			query:         "-- probe\nSELECT g FROM generate_series(1,300) g",
			isSelectQuery: true,
			expectsRows:   true,
		},
		{
			name:          "leading block comment before SELECT",
			query:         "/* probe */ SELECT * FROM users",
			isSelectQuery: true,
			expectsRows:   true,
		},
		{
			name:          "parenthesised SELECT",
			query:         "(SELECT * FROM users)",
			isSelectQuery: true,
			expectsRows:   true,
		},
		{
			name:          "doubly parenthesised SELECT",
			query:         "((SELECT * FROM users))",
			isSelectQuery: true,
			expectsRows:   true,
		},
		{
			name:        "leading comment before CREATE",
			query:       "-- probe\nCREATE TABLE test (id int)",
			isDDLQuery:  true,
			expectsRows: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			upperQuery := normalizeForClassification(tt.query)

			// Test SELECT detection
			isSelectQuery := strings.HasPrefix(upperQuery, "SELECT") ||
				strings.HasPrefix(upperQuery, "WITH") ||
				strings.HasPrefix(upperQuery, "TABLE") ||
				strings.HasPrefix(upperQuery, "VALUES")
			if isSelectQuery != tt.isSelectQuery {
				t.Errorf("isSelectQuery = %v, want %v", isSelectQuery, tt.isSelectQuery)
			}

			// Test DDL detection
			isDDLQuery := strings.HasPrefix(upperQuery, "CREATE") ||
				strings.HasPrefix(upperQuery, "DROP") ||
				strings.HasPrefix(upperQuery, "ALTER") ||
				strings.HasPrefix(upperQuery, "TRUNCATE")
			if isDDLQuery != tt.isDDLQuery {
				t.Errorf("isDDLQuery = %v, want %v", isDDLQuery, tt.isDDLQuery)
			}

			// Test DML detection
			isDMLQuery := strings.HasPrefix(upperQuery, "INSERT") ||
				strings.HasPrefix(upperQuery, "UPDATE") ||
				strings.HasPrefix(upperQuery, "DELETE")
			if isDMLQuery != tt.isDMLQuery {
				t.Errorf("isDMLQuery = %v, want %v", isDMLQuery, tt.isDMLQuery)
			}

			// Test RETURNING detection
			hasReturning := isDMLQuery && strings.Contains(upperQuery, "RETURNING")
			if hasReturning != tt.hasReturning {
				t.Errorf("hasReturning = %v, want %v", hasReturning, tt.hasReturning)
			}

			// Test final decision: does query return rows?
			returnsRows := isSelectQuery || hasReturning
			if returnsRows != tt.expectsRows {
				t.Errorf("returnsRows = %v, want %v (should use %s)",
					returnsRows, tt.expectsRows,
					map[bool]string{true: "Query()", false: "Exec()"}[tt.expectsRows])
			}
		})
	}
}

// TestApplyRowLimit verifies the text appended to enforce the row limit.
// Every clause, and the row-cap wrapper's closing parenthesis, must start on
// a new line, because PostgreSQL ends a "--" comment there; appended to the
// same line, a trailing comment in the caller's query swallowed the LIMIT
// and every row was fetched (GHSA-g9qg-3xh4-q98g).
func TestApplyRowLimit(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name              string
		query             string
		limit             int
		offset            int
		hasExistingLimit  bool
		hasExistingOffset bool
		want              string
		wantRowCap        bool
	}{
		{
			name:  "limit appended on a new line",
			query: "SELECT * FROM t",
			limit: 100,
			want:  "SELECT * FROM t\nLIMIT 101",
		},
		{
			name:  "trailing line comment cannot swallow the limit",
			query: "SELECT * FROM t -- x",
			limit: 100,
			want:  "SELECT * FROM t -- x\nLIMIT 101",
		},
		{
			name:   "trailing line comment cannot swallow the offset",
			query:  "SELECT * FROM t -- x",
			limit:  100,
			offset: 20,
			want:   "SELECT * FROM t -- x\nLIMIT 101\nOFFSET 20",
		},
		{
			name:              "existing offset left alone",
			query:             "SELECT * FROM t OFFSET 5",
			limit:             10,
			offset:            20,
			hasExistingOffset: true,
			want:              "SELECT * FROM t OFFSET 5\nLIMIT 11",
		},
		{
			name:             "existing limit wrapped with the row cap",
			query:            "SELECT * FROM t LIMIT 5000",
			limit:            100,
			hasExistingLimit: true,
			want:             "SELECT * FROM (\nSELECT * FROM t LIMIT 5000\n) AS pgedge_mcp_row_cap\nLIMIT 1001",
			wantRowCap:       true,
		},
		{
			name:             "trailing comment cannot hide the row cap's closing parenthesis",
			query:            "SELECT 1 LIMIT 1) s, t --",
			limit:            100,
			hasExistingLimit: true,
			want:             "SELECT * FROM (\nSELECT 1 LIMIT 1) s, t --\n) AS pgedge_mcp_row_cap\nLIMIT 1001",
			wantRowCap:       true,
		},
		{
			name:             "row cap with offset",
			query:            "SELECT * FROM t LIMIT 5000 -- x",
			limit:            100,
			offset:           7,
			hasExistingLimit: true,
			want:             "SELECT * FROM (\nSELECT * FROM t LIMIT 5000 -- x\n) AS pgedge_mcp_row_cap\nLIMIT 1001\nOFFSET 7",
			wantRowCap:       true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, rowCap := applyRowLimit(tt.query, tt.limit, tt.offset, tt.hasExistingLimit, tt.hasExistingOffset)
			if got != tt.want {
				t.Errorf("query = %q, want %q", got, tt.want)
			}
			if rowCap != tt.wantRowCap {
				t.Errorf("rowCapApplied = %v, want %v", rowCap, tt.wantRowCap)
			}
		})
	}
}

// queryHasClauseTests backs TestQueryHasClause. It verifies that LIMIT/OFFSET
// detection only fires on a real clause, not on the word "limit"/"offset"
// appearing in a string literal, a quoted identifier, a comment, or an
// identifier that merely contains it. See GitHub issue #260, where a query
// mentioning "credit limit" was wrongly treated as already capped and
// returned every row instead of the requested number.
var queryHasClauseTests = []struct {
	name           string
	query          string
	pattern        *regexp.Regexp
	expectDetected bool
}{
	{
		name:           "real LIMIT clause",
		query:          "SELECT * FROM t LIMIT 10",
		pattern:        limitKeywordPattern,
		expectDetected: true,
	},
	{
		name:           "real OFFSET clause",
		query:          "SELECT * FROM t OFFSET 10",
		pattern:        offsetKeywordPattern,
		expectDetected: true,
	},
	{
		name:           "word in string literal is not a clause",
		query:          "SELECT * FROM t WHERE note = 'credit limit exceeded'",
		pattern:        limitKeywordPattern,
		expectDetected: false,
	},
	{
		name:           "word in quoted identifier is not a clause",
		query:          `SELECT "credit limit" FROM t`,
		pattern:        limitKeywordPattern,
		expectDetected: false,
	},
	{
		name:           "word in a comment is not a clause",
		query:          "SELECT * FROM t -- check the credit limit\n",
		pattern:        limitKeywordPattern,
		expectDetected: false,
	},
	{
		name:           "column named credit_limit is not a clause",
		query:          "SELECT credit_limit FROM t",
		pattern:        limitKeywordPattern,
		expectDetected: false,
	},
	{
		name:           "word in string literal is not an offset clause",
		query:          "SELECT * FROM t WHERE note = 'apply the offset'",
		pattern:        offsetKeywordPattern,
		expectDetected: false,
	},
	{
		name:           "LIMIT inside a subquery is not an outer clause",
		query:          "SELECT * FROM parent WHERE id IN (SELECT parent_id FROM child LIMIT 1)",
		pattern:        limitKeywordPattern,
		expectDetected: false,
	},
	{
		name:           "OFFSET inside a subquery is not an outer clause",
		query:          "SELECT * FROM parent WHERE id IN (SELECT parent_id FROM child OFFSET 1)",
		pattern:        offsetKeywordPattern,
		expectDetected: false,
	},
	{
		name:           "LIMIT inside a CTE is not an outer clause",
		query:          "WITH recent AS (SELECT * FROM t LIMIT 5) SELECT * FROM recent",
		pattern:        limitKeywordPattern,
		expectDetected: false,
	},
	{
		name:           "real LIMIT clause after a subquery with its own LIMIT",
		query:          "SELECT * FROM (SELECT * FROM t LIMIT 5) sub LIMIT 10",
		pattern:        limitKeywordPattern,
		expectDetected: true,
	},
	{
		name:           "dollar-sign identifier ending in limit is not a clause",
		query:          "SELECT foo$limit FROM t",
		pattern:        limitKeywordPattern,
		expectDetected: false,
	},
	{
		name:           "dollar-sign identifier ending in offset is not a clause",
		query:          "SELECT foo$offset FROM t",
		pattern:        offsetKeywordPattern,
		expectDetected: false,
	},
	{
		name:           "whole-statement-wrapped LIMIT is a top-level clause",
		query:          "(SELECT * FROM t LIMIT 5)",
		pattern:        limitKeywordPattern,
		expectDetected: true,
	},
	{
		name:           "doubly whole-statement-wrapped LIMIT is a top-level clause",
		query:          "((SELECT * FROM t LIMIT 5))",
		pattern:        limitKeywordPattern,
		expectDetected: true,
	},
	{
		name:           "whole-statement-wrapped OFFSET is a top-level clause",
		query:          "(SELECT * FROM t OFFSET 5)",
		pattern:        offsetKeywordPattern,
		expectDetected: true,
	},
	{
		name:           "LIMIT inside only the first branch of a UNION is not a top-level clause",
		query:          "(SELECT * FROM t LIMIT 5) UNION (SELECT * FROM u)",
		pattern:        limitKeywordPattern,
		expectDetected: false,
	},
	{
		name:           "trailing LIMIT after a parenthesised UNION is still a top-level clause",
		query:          "(SELECT * FROM t) UNION (SELECT * FROM u) LIMIT 50",
		pattern:        limitKeywordPattern,
		expectDetected: true,
	},
	{
		name:           "FETCH FIRST n ROWS ONLY is a limit clause",
		query:          "SELECT * FROM t FETCH FIRST 200 ROWS ONLY",
		pattern:        fetchFirstPattern,
		expectDetected: true,
	},
	{
		name:           "FETCH NEXT n ROW ONLY is a limit clause",
		query:          "SELECT * FROM t OFFSET 5 FETCH NEXT 1 ROW ONLY",
		pattern:        fetchFirstPattern,
		expectDetected: true,
	},
	{
		name:           "FETCH FIRST ROW ONLY without a count is a limit clause",
		query:          "SELECT * FROM t FETCH FIRST ROW ONLY",
		pattern:        fetchFirstPattern,
		expectDetected: true,
	},
	{
		name:           "FETCH FIRST inside a subquery is not an outer clause",
		query:          "SELECT * FROM parent WHERE id IN (SELECT parent_id FROM child FETCH FIRST 1 ROW ONLY)",
		pattern:        fetchFirstPattern,
		expectDetected: false,
	},
	{
		name:           "word FETCH in a comment is not a clause",
		query:          "SELECT * FROM t -- FETCH FIRST 1 ROW ONLY\n",
		pattern:        fetchFirstPattern,
		expectDetected: false,
	},
	{
		name:           "plain LIMIT query does not match the FETCH pattern",
		query:          "SELECT * FROM t LIMIT 10",
		pattern:        fetchFirstPattern,
		expectDetected: false,
	},
	{
		name:           "FETCH FIRST n ROWS WITH TIES is a limit clause",
		query:          "SELECT * FROM t ORDER BY val FETCH FIRST 3 ROWS WITH TIES",
		pattern:        fetchFirstPattern,
		expectDetected: true,
	},
	{
		name:           "FETCH NEXT n ROWS WITH TIES is a limit clause",
		query:          "SELECT * FROM t ORDER BY val OFFSET 1 FETCH NEXT 3 ROWS WITH TIES",
		pattern:        fetchFirstPattern,
		expectDetected: true,
	},
	{
		name:           "FETCH FIRST ... WITH TIES with extra whitespace is still a limit clause",
		query:          "SELECT * FROM t ORDER BY val FETCH FIRST 3 ROWS  WITH   TIES",
		pattern:        fetchFirstPattern,
		expectDetected: true,
	},
	{
		name:           "FETCH FIRST ... ROWS WITHOUT TIES does not falsely match WITH TIES",
		query:          "SELECT * FROM t ORDER BY val FETCH FIRST 3 ROWS WITHOUT TIES",
		pattern:        fetchFirstPattern,
		expectDetected: false,
	},
	{
		name:           "FETCH FIRST ... WITH TIES inside a subquery is not an outer clause",
		query:          "SELECT * FROM parent WHERE id IN (SELECT id FROM child ORDER BY val FETCH FIRST 1 ROWS WITH TIES)",
		pattern:        fetchFirstPattern,
		expectDetected: false,
	},
}

func TestStripLeadingParens(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{"no parens", "SELECT 1", "SELECT 1"},
		{"single wrap", "(SELECT 1)", "SELECT 1"},
		{"double wrap", "((SELECT 1))", "SELECT 1"},
		{"wrap with surrounding whitespace", "( SELECT 1 )", "SELECT 1"},
		{"unbalanced left as-is", "(SELECT 1", "(SELECT 1"},
		{"empty parens left as-is", "()", "()"},
		{"union of two parenthesised selects keeps first clause only", "(SELECT 1) UNION (SELECT 2)", "SELECT 1"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := stripLeadingParens(tt.input); got != tt.want {
				t.Errorf("stripLeadingParens(%q) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}

func TestQueryHasClause(t *testing.T) {
	for _, tt := range queryHasClauseTests {
		t.Run(tt.name, func(t *testing.T) {
			got := queryHasClause(tt.pattern, tt.query)
			if got != tt.expectDetected {
				t.Errorf("queryHasClause(%q) = %v, want %v", tt.query, got, tt.expectDetected)
			}
		})
	}
}

func TestResolveRowLimit(t *testing.T) {
	tests := []struct {
		name string
		args map[string]any
		want int
	}{
		{"missing falls back to default", map[string]any{}, defaultRowLimit},
		{"typical float64 from JSON", map[string]any{"limit": float64(50)}, 50},
		{"typical int", map[string]any{"limit": 250}, 250},
		{"minimum boundary", map[string]any{"limit": float64(1)}, 1},
		{"maximum boundary", map[string]any{"limit": float64(1000)}, 1000},
		{"zero falls back to default, not unbounded", map[string]any{"limit": float64(0)}, defaultRowLimit},
		{"negative falls back to default, not unbounded", map[string]any{"limit": float64(-5)}, defaultRowLimit},
		{"above maximum falls back to default", map[string]any{"limit": float64(30000)}, defaultRowLimit},
		{"non-numeric type falls back to default", map[string]any{"limit": "100"}, defaultRowLimit},
		{"fractional value falls back to default", map[string]any{"limit": 1000.9}, defaultRowLimit},
		{"small fractional value falls back to default", map[string]any{"limit": 1.5}, defaultRowLimit},
		{"NaN falls back to default", map[string]any{"limit": math.NaN()}, defaultRowLimit},
		{"positive infinity falls back to default", map[string]any{"limit": math.Inf(1)}, defaultRowLimit},
		{"negative infinity falls back to default", map[string]any{"limit": math.Inf(-1)}, defaultRowLimit},
		{"max float64 falls back to default rather than overflowing int", map[string]any{"limit": math.MaxFloat64}, defaultRowLimit},
		{"negative max float64 falls back to default rather than overflowing int", map[string]any{"limit": -math.MaxFloat64}, defaultRowLimit},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := resolveRowLimit(tt.args); got != tt.want {
				t.Errorf("resolveRowLimit(%v) = %d, want %d", tt.args, got, tt.want)
			}
		})
	}
}

func TestFormatResultsAsTSV(t *testing.T) {
	tests := []struct {
		name        string
		columnNames []string
		results     [][]interface{}
		expected    string
	}{
		{
			name:        "empty columns",
			columnNames: []string{},
			results:     [][]interface{}{},
			expected:    "",
		},
		{
			name:        "header only (no results)",
			columnNames: []string{"id", "name", "email"},
			results:     [][]interface{}{},
			expected:    "id\tname\temail",
		},
		{
			name:        "single row",
			columnNames: []string{"id", "name"},
			results:     [][]interface{}{{1, "Alice"}},
			expected:    "id\tname\n1\tAlice",
		},
		{
			name:        "multiple rows",
			columnNames: []string{"id", "name", "active"},
			results: [][]interface{}{
				{1, "Alice", true},
				{2, "Bob", false},
			},
			expected: "id\tname\tactive\n1\tAlice\ttrue\n2\tBob\tfalse",
		},
		{
			name:        "with null values",
			columnNames: []string{"id", "name", "email"},
			results: [][]interface{}{
				{1, "Alice", nil},
				{2, nil, "bob@example.com"},
			},
			expected: "id\tname\temail\n1\tAlice\t\\N\n2\t\\N\tbob@example.com",
		},
		{
			name:        "with special characters",
			columnNames: []string{"id", "notes"},
			results: [][]interface{}{
				{1, "line1\nline2"},
				{2, "col1\tcol2"},
			},
			expected: "id\tnotes\n1\tline1\\nline2\n2\tcol1\\tcol2",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := FormatResultsAsTSV(tt.columnNames, nil, tt.results)
			if result != tt.expected {
				t.Errorf("FormatResultsAsTSV() = %q, want %q", result, tt.expected)
			}
		})
	}
}

func TestValidateReadOnlyQuery(t *testing.T) {
	tests := []struct {
		name string
		// query is the statement handed to the guard.
		query string
		// errContains, when set, is a substring the rejection must mention.
		// An empty value means the query must be accepted.
		errContains string
	}{
		// Ordinary read-only work must pass untouched.
		{
			name:  "safe SELECT query",
			query: "SELECT * FROM users",
		},
		{
			name:  "safe SELECT with WHERE clause",
			query: "SELECT id, name FROM users WHERE active = true",
		},
		{
			name:  "safe SHOW command",
			query: "SHOW server_version",
		},
		{
			name:  "safe query with transaction keyword",
			query: "SELECT * FROM transaction_logs",
		},
		{
			name:  "safe query with read_only keyword",
			query: "SELECT * FROM read_only_replicas",
		},
		{
			name:  "single statement with trailing semicolon",
			query: "SELECT 1;",
		},
		{
			// Previously rejected: the old guard matched the setting name
			// anywhere, including inside a string literal, so an ordinary
			// lookup in a configuration table was refused. The name alone is
			// harmless without something capable of changing a setting.
			name:  "setting name inside a literal is not a change attempt",
			query: "SELECT * FROM config WHERE key = 'transaction_read_only'",
		},
		{
			name:  "setting name in a comment is not a change attempt",
			query: "SELECT 1 -- transaction_read_only",
		},

		// The setting names, reached directly or through set_config. Any
		// set_config() call is now refused outright (see the dedicated
		// set_config test below), so these two specifically confirm that a
		// literal read-only-related setting name is still refused, just
		// through the broader rule rather than the GUC-name check.
		{
			name:        "uppercase TRANSACTION_READ_ONLY",
			query:       "SELECT set_config('TRANSACTION_READ_ONLY', 'off', true)",
			errContains: "set_config",
		},
		{
			name:        "mixed case Transaction_Read_Only",
			query:       "SELECT set_config('Transaction_Read_Only', 'off', true)",
			errContains: "set_config",
		},
		{
			name:        "default_transaction_read_only",
			query:       "SET default_transaction_read_only = off",
			errContains: "transaction_read_only",
		},
		{
			name:        "DEFAULT_TRANSACTION_READ_ONLY uppercase",
			query:       "SET DEFAULT_TRANSACTION_READ_ONLY TO off",
			errContains: "transaction_read_only",
		},
		{
			name:        "quoted setting name",
			query:       `SET "default_transaction_read_only" = off`,
			errContains: "transaction_read_only",
		},
		{
			name:        "RESET of the setting",
			query:       "RESET default_transaction_read_only",
			errContains: "transaction_read_only",
		},

		// The transaction access mode, which the original guard never
		// mentioned and which was the reported bypass.
		{
			name:        "SET TRANSACTION READ WRITE",
			query:       "SET TRANSACTION READ WRITE",
			errContains: "read-write transaction mode",
		},
		{
			name:        "lower case set transaction read write",
			query:       "set transaction read write",
			errContains: "read-write transaction mode",
		},
		{
			name:        "BEGIN READ WRITE",
			query:       "BEGIN READ WRITE",
			errContains: "read-write transaction mode",
		},
		{
			name:        "START TRANSACTION READ WRITE",
			query:       "START TRANSACTION READ WRITE",
			errContains: "read-write transaction mode",
		},
		{
			name:        "READ WRITE split across whitespace and a comment",
			query:       "SET TRANSACTION READ /* sneaky */ WRITE",
			errContains: "read-write transaction mode",
		},
		{
			name:        "SET SESSION CHARACTERISTICS AS TRANSACTION READ WRITE",
			query:       "SET SESSION CHARACTERISTICS AS TRANSACTION READ WRITE",
			errContains: "read-write transaction mode",
		},
		{
			name:        "SET SESSION CHARACTERISTICS on its own",
			query:       "SET SESSION CHARACTERISTICS AS TRANSACTION ISOLATION LEVEL SERIALIZABLE",
			errContains: "session transaction characteristics",
		},

		// Session state resets, which clear the session-level default
		// applied when the pooled connection was established.
		{
			name:        "RESET ALL",
			query:       "RESET ALL",
			errContains: "RESET ALL",
		},
		{
			name:        "DISCARD ALL",
			query:       "DISCARD ALL",
			errContains: "DISCARD",
		},

		// Transaction control, which ends the transaction the server opened.
		{
			name:        "COMMIT",
			query:       "COMMIT",
			errContains: "transaction control",
		},
		{
			name:        "ROLLBACK",
			query:       "ROLLBACK",
			errContains: "transaction control",
		},
		{
			name:        "BEGIN on its own",
			query:       "BEGIN",
			errContains: "transaction control",
		},

		// Statement smuggling, the channel that made the above exploitable.
		{
			name:        "two statements",
			query:       "SELECT 1; DELETE FROM users",
			errContains: "multiple SQL statements",
		},
		{
			name:        "commit then write",
			query:       "COMMIT; BEGIN READ WRITE; CREATE TABLE pwn(i int); COMMIT",
			errContains: "multiple SQL statements",
		},
		{
			name:        "statement hidden behind a leading comment",
			query:       "/* comment */ SELECT 1; CREATE TABLE pwn(i int)",
			errContains: "multiple SQL statements",
		},
		{
			name:        "semicolon inside a literal is not a separator",
			query:       "SELECT * FROM t WHERE note = 'a; b'",
			errContains: "",
		},

		// Role changes.
		{
			name:        "SET ROLE",
			query:       "SET ROLE postgres",
			errContains: "SET ROLE",
		},
		{
			name:        "SET SESSION AUTHORIZATION",
			query:       "SET SESSION AUTHORIZATION postgres",
			errContains: "SESSION AUTHORIZATION",
		},
		// A quoted setting name is still the setting; SET "role" = 'w'
		// switched current_user for later requests on PostgreSQL 18.
		{
			name:        "SET with a quoted role",
			query:       `SET "role" = 'w'`,
			errContains: "SET ROLE",
		},
		{
			name:        "SET SESSION with a quoted role after a comment",
			query:       `/* x */ SET SESSION "role" TO w`,
			errContains: "SET ROLE",
		},
		{
			name:        "SET LOCAL ROLE",
			query:       "SET LOCAL ROLE w",
			errContains: "SET ROLE",
		},
		{
			name:        "session_authorization set by parameter name",
			query:       "SET session_authorization = 'w'",
			errContains: "SESSION AUTHORIZATION",
		},
		{
			name:        "quoted session_authorization",
			query:       `SET "session_authorization" TO 'w'`,
			errContains: "SESSION AUTHORIZATION",
		},
		{
			name:  "column named role",
			query: `SELECT "role", role FROM t`,
		},
		{
			name:  "quoted alias reading like SET ROLE",
			query: `SELECT 1 AS "set role"`,
		},
		// standard_conforming_strings off and client encodings such as SJIS
		// both let a later request hide code inside what the scanner reads
		// as a literal (GHSA-x7f8-wj9r-jf84).
		{
			name:        "standard_conforming_strings off",
			query:       "SET standard_conforming_strings = off",
			errContains: "standard_conforming_strings",
		},
		{
			name:        "quoted standard_conforming_strings",
			query:       `SET "standard_conforming_strings" TO off`,
			errContains: "standard_conforming_strings",
		},
		{
			name:        "SET SESSION standard_conforming_strings",
			query:       "SET SESSION standard_conforming_strings = off",
			errContains: "standard_conforming_strings",
		},
		{
			name:        "SET LOCAL standard_conforming_strings",
			query:       "set local Standard_Conforming_Strings = off",
			errContains: "standard_conforming_strings",
		},
		{
			name:        "RESET standard_conforming_strings",
			query:       "RESET standard_conforming_strings",
			errContains: "standard_conforming_strings",
		},
		{
			name:        "SET NAMES",
			query:       "SET NAMES 'SJIS'",
			errContains: "client_encoding",
		},
		{
			name:        "SET client_encoding",
			query:       "SET client_encoding = 'SJIS'",
			errContains: "client_encoding",
		},
		{
			name:        "quoted client_encoding",
			query:       `SET "client_encoding" TO 'SJIS'`,
			errContains: "client_encoding",
		},
		{
			name:        "RESET client_encoding",
			query:       "RESET client_encoding",
			errContains: "client_encoding",
		},
		{
			name:        "set_config of standard_conforming_strings",
			query:       "SELECT set_config('standard_conforming_strings', 'off', false)",
			errContains: "set_config",
		},
		{
			name:        "set_config of client_encoding",
			query:       `SELECT "set_config"('client_encoding', 'SJIS', false)`,
			errContains: "set_config",
		},
		{
			name:  "reading standard_conforming_strings and client_encoding",
			query: "SELECT current_setting('standard_conforming_strings'), current_setting('client_encoding')",
		},
		{
			name:  "SHOW client_encoding",
			query: "SHOW client_encoding",
		},
		{
			name:  "quoted alias reading like SET NAMES",
			query: `SELECT 1 AS "set names"`,
		},
		{
			name:        "ALTER ROLE persisting a changed default",
			query:       "ALTER ROLE mcp_app SET default_transaction_read_only = off",
			errContains: "ALTER ROLE",
		},

		// Writes that happen outside the transaction's scope, which the
		// read-only access mode does not prevent at all.
		{
			name:        "DO block",
			query:       "DO $$ BEGIN PERFORM 1; END $$",
			errContains: "DO blocks",
		},
		{
			name:        "DO block bypass attempt",
			query:       "DO $$ BEGIN PERFORM set_config('transaction_read_only', 'off', true); EXECUTE 'DELETE FROM users'; END $$",
			errContains: "DO blocks",
		},
		{
			name:        "COPY TO PROGRAM",
			query:       "COPY (SELECT 1) TO PROGRAM 'curl http://example.com'",
			errContains: "COPY ... TO PROGRAM",
		},
		// COPY ... TO a file writes on the server; each form of string
		// constant PostgreSQL accepts as the file name is covered.
		{
			name:        "COPY TO a file",
			query:       "COPY (SELECT 1) TO '/tmp/x'",
			errContains: "server file",
		},
		{
			name:        "COPY TO a file with no space and options",
			query:       "copy t to'/tmp/x' WITH (FORMAT csv)",
			errContains: "server file",
		},
		{
			name:        "COPY TO a file named by an escape string",
			query:       "COPY t TO E'/tmp/x'",
			errContains: "server file",
		},
		{
			name:        "COPY TO a file named by a Unicode escape string",
			query:       "COPY t TO /* c */ U&'/tmp/x'",
			errContains: "server file",
		},
		{
			name:        "COPY TO a file named by a dollar-quoted string",
			query:       "COPY t TO $$/tmp/x$$",
			errContains: "server file",
		},
		{
			name:        "COPY TO a file named by a tagged dollar-quoted string",
			query:       "COPY (SELECT 'TO') TO $f$/tmp/x$f$",
			errContains: "server file",
		},
		{
			name:  "COPY TO STDOUT",
			query: "COPY (SELECT 'a' AS x) TO STDOUT WITH (FORMAT csv, DELIMITER ',')",
		},
		{
			name:        "lo_export",
			query:       "SELECT lo_export(1234, '/tmp/x')",
			errContains: "server-side file modification",
		},
		{
			name:        "dblink write",
			query:       "SELECT dblink_exec('dbname=postgres', 'CREATE TABLE pwn(i int)')",
			errContains: "dblink",
		},
		// set_config() is refused outright, not just when it names a
		// read-only-related setting as literal text: found by manual testing
		// against a live database, a call whose arguments are built from
		// chr()/concatenation at runtime evades the GUC-name check (residue
		// and bare both only ever see the chr()/|| expression, never the
		// literal string "default_transaction_read_only"), and was confirmed
		// to actually flip the session's default_transaction_read_only to
		// "off" against a real server before this rule existed.
		{
			name:        "set_config with a literal setting name",
			query:       "SELECT set_config('some_other_setting', 'value', false)",
			errContains: "set_config",
		},
		{
			name: "set_config with the setting name built at runtime, not written as text",
			query: "SELECT set_config(" +
				"chr(100)||chr(101)||chr(102)||chr(97)||chr(117)||chr(108)||chr(116)||chr(95)||" +
				"chr(116)||chr(114)||chr(97)||chr(110)||chr(115)||chr(97)||chr(99)||chr(116)||" +
				"chr(105)||chr(111)||chr(110)||chr(95)||chr(114)||chr(101)||chr(97)||chr(100)||" +
				"chr(95)||chr(111)||chr(110)||chr(108)||chr(121), chr(111)||chr(102)||chr(102), false)",
			errContains: "set_config",
		},
		{
			// scan.l ends a line comment at a carriage return too, so the
			// SET after it is code and must be seen.
			name:        "carriage return ends a comment hiding a setting change",
			query:       "SELECT 1 --\r; SET default_transaction_read_only = off",
			errContains: "multiple SQL statements",
		},
		{
			name:        "vertical tab between READ and WRITE",
			query:       "SET TRANSACTION READ\vWRITE",
			errContains: "read-write",
		},
		{
			name:        "schema-qualified pg_catalog.set_config",
			query:       "SELECT pg_catalog.set_config('some_other_setting', 'value', false)",
			errContains: "set_config",
		},
		// PostgreSQL resolves a quoted function name exactly as it does the
		// unquoted one, so every quoted spelling must be refused too
		// (GHSA-x7f8-wj9r-jf84). Each of the dblink forms below was
		// confirmed to commit a write from a read-only transaction against
		// PostgreSQL 18.
		{
			name:        "quoted dblink",
			query:       `SELECT "dblink"('dbname=x', 'INSERT INTO canary VALUES (1)')`,
			errContains: "dblink",
		},
		{
			name:        "schema-qualified quoted dblink_exec with a comment before the parenthesis",
			query:       "SELECT public . \"dblink_exec\" -- c\n ('dbname=x', 'INSERT INTO canary VALUES (1)')",
			errContains: "dblink",
		},
		{
			name:        "quoted set_config",
			query:       `SELECT "set_config"('default_transaction_read_only', 'off', false)`,
			errContains: "set_config",
		},
		{
			name:        "schema-qualified quoted set_config",
			query:       `SELECT pg_catalog."set_config"('some_other_setting', 'value', false)`,
			errContains: "set_config",
		},
		{
			name:        "quoted set_config in upper case is refused conservatively",
			query:       `SELECT "SET_CONFIG"('some_other_setting', 'value', false)`,
			errContains: "set_config",
		},
		{
			name:        "quoted lo_export",
			query:       `SELECT "lo_export"(1234, '/tmp/x')`,
			errContains: "server-side file modification",
		},
		{
			name:        "quoted pg_file_write",
			query:       `SELECT "pg_file_write"('x', 'y', false)`,
			errContains: "server-side file modification",
		},
		{
			name:        "Unicode-escaped dblink",
			query:       `SELECT U&"\0064blink_exec"('dbname=x', 'INSERT INTO canary VALUES (1)')`,
			errContains: "Unicode-escaped",
		},
		{
			name:        "Unicode-escaped dblink with a UESCAPE clause",
			query:       `SELECT u&"!0064blink_exec" UESCAPE E'!'/*x*/('dbname=x', 'INSERT INTO canary VALUES (1)')`,
			errContains: "Unicode-escaped",
		},
		{
			name:        "Unicode-escaped column is refused too",
			query:       `SELECT U&"\0061" FROM t`,
			errContains: "Unicode-escaped",
		},
		// Attribute notation runs x.f as f(x), with no parenthesis after the
		// name, and does so for a text argument; each of these committed a
		// write through an open dblink connection against PostgreSQL 18.
		{
			name:        "dblink_exec in attribute notation",
			query:       "SELECT ('INSERT INTO canary VALUES (1)').dblink_exec",
			errContains: "dblink",
		},
		{
			name:        "quoted dblink_exec in attribute notation",
			query:       `SELECT ('INSERT INTO canary VALUES (1)') . "dblink_exec"`,
			errContains: "dblink",
		},
		{
			name:        "dblink_exec in attribute notation on a FROM alias",
			query:       "SELECT f.dblink_exec FROM CAST('INSERT INTO canary VALUES (1)' AS text) AS f",
			errContains: "dblink",
		},
		{
			name:        "dblink_connect in attribute notation on a subscript",
			query:       "SELECT (ARRAY['dbname=x'])[1].dblink_connect",
			errContains: "dblink",
		},
		{
			name:        "dblink_connect_u in attribute notation",
			query:       "SELECT ('dbname=x').DBLINK_CONNECT_U",
			errContains: "dblink",
		},
		{
			name:        "dblink in attribute notation",
			query:       `SELECT ('dbname=x')."dblink"`,
			errContains: "dblink",
		},
		{
			name:        "schema-qualified call to a dblink function with several arguments",
			query:       "SELECT * FROM public.dblink_build_sql_insert('t', '1', 1, '{1}', '{1}')",
			errContains: "dblink",
		},
		// After a dot only dblink's single-argument functions are refused,
		// since attribute notation passes exactly one argument.
		{
			name:  "qualified column named like dblink",
			query: `SELECT t."dblink_notes" FROM t`,
		},
		{
			name:  "schema-qualified table named like dblink",
			query: "SELECT * FROM public.dblink_audit",
		},
		{
			name:  "qualified column named after a dblink function with two arguments",
			query: "SELECT t.dblink_open FROM t",
		},
		{
			// A set_config call inside a literal is only matched in bare,
			// where the quotes around a quoted name are still present. The
			// literal is refused even when nothing runs it, since a
			// user-defined function taking it as an argument could.
			name:        "quoted set_config inside a literal",
			query:       `SELECT my_runner('SELECT "set_config"(''default_transaction_read_only'', ''off'', false)')`,
			errContains: "transaction_read_only",
		},
		// Built-ins that run SQL given as a string reach dblink from inside
		// a literal, where the guard does not look; each of these committed
		// a write from a read-only transaction against PostgreSQL 18.
		{
			name:        "dblink_exec run by query_to_xml",
			query:       "SELECT query_to_xml('SELECT dblink_exec(''dbname=x'', ''INSERT INTO canary VALUES (1)'')', true, false, '')",
			errContains: "run SQL given as a string",
		},
		{
			name:        "quoted, schema-qualified query_to_xml_and_xmlschema",
			query:       `SELECT pg_catalog."query_to_xml_and_xmlschema"('SELECT 1', true, false, '')`,
			errContains: "run SQL given as a string",
		},
		{
			name:        "dblink_exec run by ts_stat",
			query:       "SELECT * FROM ts_stat($q$SELECT dblink_exec('dbname=x', 'INSERT INTO canary VALUES (1)')::tsvector$q$)",
			errContains: "run SQL given as a string",
		},
		{
			name:        "ts_stat in attribute notation",
			query:       "SELECT ('SELECT ''a''::tsvector').ts_stat",
			errContains: "run SQL given as a string",
		},
		{
			name:        "dblink_exec run by ts_rewrite",
			query:       "SELECT ts_rewrite('a'::tsquery, $q$SELECT 'a'::tsquery, 'b'::tsquery FROM dblink_exec('dbname=x', 'INSERT INTO canary VALUES (1)')$q$)",
			errContains: "run SQL given as a string",
		},
		{
			name:        "dblink_exec run by crosstab",
			query:       "SELECT * FROM crosstab($q$SELECT 'r'::text, 'c'::text, x FROM dblink_exec('dbname=x', 'INSERT INTO canary VALUES (1)') x$q$) AS ct(r text, c1 text)",
			errContains: "run SQL given as a string",
		},
		{
			name:        "quoted crosstab3",
			query:       `SELECT * FROM public."crosstab3"('SELECT 1')`,
			errContains: "run SQL given as a string",
		},
		{
			name:        "crosstab in attribute notation",
			query:       "SELECT ('SELECT 1').crosstab",
			errContains: "run SQL given as a string",
		},
		{
			name:        "dblink_exec injected through the connectby table name",
			query:       "SELECT * FROM connectby($q$(SELECT 'a'::text AS k, 'b'::text AS p FROM dblink_exec('dbname=x', 'INSERT INTO canary VALUES (1)') x) s$q$, 'k', 'p', 'b', 0) AS t(k text, p text, lvl int)",
			errContains: "run SQL given as a string",
		},
		{
			name:        "dblink_exec injected through the xpath_table relation",
			query:       "SELECT * FROM xpath_table('i', 'd', $q$(SELECT 1 AS i, '<a/>'::text AS d, dblink_exec('dbname=x', 'INSERT INTO canary VALUES (1)') AS x) s$q$, '/a', 'true') AS t(i int, a text)",
			errContains: "xpath_table",
		},
		{
			name:        "quoted, schema-qualified xpath_table",
			query:       `SELECT * FROM public . "xpath_table"('i', 'd', 's', '/a', 'true') AS t(i int, a text)`,
			errContains: "xpath_table",
		},
		{
			name:  "xml2 xpath_string",
			query: "SELECT xpath_string('<a>b</a>', '/a')",
		},
		{
			// normal_rand is the one tablefunc function that runs no SQL.
			name:  "tablefunc normal_rand",
			query: "SELECT * FROM normal_rand(10, 0, 1)",
		},
		{
			// query_to_xmlschema plans its query but never runs it.
			name:  "query_to_xmlschema",
			query: "SELECT query_to_xmlschema('SELECT 1', true, false, '')",
		},
		// Quoted names that are not refused function calls must still pass.
		{
			name:  "quoted column named like dblink",
			query: `SELECT "dblink_notes", "set_config" FROM t`,
		},
		{
			name:  "quoted column with READ WRITE in its name",
			query: `SELECT "read write" FROM t`,
		},
		{
			name:  "quoted user function",
			query: `SELECT "MyFunc"(1)`,
		},
		{
			name:  "dblink call inside a string literal is not code",
			query: `SELECT 'select "dblink"(1)' AS note`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateReadOnlyQuery(tt.query)

			if tt.errContains == "" {
				if err != nil {
					t.Errorf("unexpected rejection of %q: %v", tt.query, err)
				}
				return
			}

			if err == nil {
				t.Fatalf("expected rejection of %q, got nil", tt.query)
			}
			if !strings.Contains(err.Error(), tt.errContains) {
				t.Errorf("rejection of %q should mention %q, got: %v",
					tt.query, tt.errContains, err)
			}
		})
	}
}

func TestStripSQLNoise(t *testing.T) {
	tests := []struct {
		name        string
		query       string
		wantResidue string
		wantBare    string
	}{
		{
			name:        "plain statement is unchanged",
			query:       "SELECT 1",
			wantResidue: "SELECT 1",
			wantBare:    "SELECT 1",
		},
		{
			name:        "string literal is emptied in the residue only",
			query:       "SELECT 'abc'",
			wantResidue: "SELECT ''",
			wantBare:    "SELECT 'abc'",
		},
		{
			name:        "doubled quote does not end the literal",
			query:       "SELECT 'a''b', 1",
			wantResidue: "SELECT '', 1",
			wantBare:    "SELECT 'a''b', 1",
		},
		{
			name:        "line comment becomes a separator",
			query:       "SELECT 1 -- DROP TABLE t\n, 2",
			wantResidue: "SELECT 1  \n, 2",
			wantBare:    "SELECT 1  \n, 2",
		},
		{
			name:        "nested block comment is removed entirely",
			query:       "SELECT /* a /* b */ c */ 1",
			wantResidue: "SELECT   1",
			wantBare:    "SELECT   1",
		},
		{
			name:        "quoted identifier is emptied in the residue only",
			query:       `SELECT "col" FROM t`,
			wantResidue: `SELECT "" FROM t`,
			wantBare:    `SELECT "col" FROM t`,
		},
		{
			name:        "dollar quoted body is emptied in the residue only",
			query:       "DO $tag$ DELETE FROM t; $tag$",
			wantResidue: "DO $tag$$tag$",
			wantBare:    "DO $tag$ DELETE FROM t; $tag$",
		},
		{
			name:        "positional parameters are not dollar quotes",
			query:       "SELECT $1, $2",
			wantResidue: "SELECT $1, $2",
			wantBare:    "SELECT $1, $2",
		},
		{
			// An unterminated construct must not swallow the rest of the
			// statement into a literal, because that would hide code from
			// every check that runs on the residue.
			name:        "unterminated dollar quote is treated as code",
			query:       "SELECT $tag$ ; DROP TABLE t",
			wantResidue: "SELECT $tag$ ; DROP TABLE t",
			wantBare:    "SELECT $tag$ ; DROP TABLE t",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			residue, bare := stripSQLNoise(tt.query)
			if residue != tt.wantResidue {
				t.Errorf("residue: got %q, want %q", residue, tt.wantResidue)
			}
			if bare != tt.wantBare {
				t.Errorf("bare: got %q, want %q", bare, tt.wantBare)
			}
		})
	}
}

func TestHasMultipleStatements(t *testing.T) {
	tests := []struct {
		residue string
		want    bool
	}{
		{"SELECT 1", false},
		{"SELECT 1;", false},
		{"SELECT 1;  ", false},
		{"SELECT 1;;", false},
		{"SELECT 1; SELECT 2", true},
		{"SELECT 1; SELECT 2;", true},
	}

	for _, tt := range tests {
		t.Run(tt.residue, func(t *testing.T) {
			if got := hasMultipleStatements(tt.residue); got != tt.want {
				t.Errorf("hasMultipleStatements(%q) = %v, want %v",
					tt.residue, got, tt.want)
			}
		})
	}
}

// TestQueryDatabase_IgnoresInlineConnectionString guards GHSA-cjg3-xx5r-ffjf:
// a connection string embedded in the query must never be opened, since
// that path connected with the server's ambient credentials and bypassed
// the database access controls.
//
// The handler is driven against the live test database so that the query
// genuinely reaches execution (issue #320). The inline target is the same
// server with a unique application_name, which makes it reachable: had the
// removed parsing come back, the handler would connect to it and run the
// probe there. The probe returns upper(application_name) rather than the
// setting itself because the response echoes the SQL, inline string and all,
// so only the upper-cased form can show which connection ran the query.
func TestQueryDatabase_IgnoresInlineConnectionString(t *testing.T) {
	connStr := os.Getenv("TEST_PGEDGE_POSTGRES_CONNECTION_STRING")
	if connStr == "" {
		t.Skip("TEST_PGEDGE_POSTGRES_CONNECTION_STRING not set, skipping live database test")
	}

	u, err := url.Parse(connStr)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") {
		t.Fatalf("TEST_PGEDGE_POSTGRES_CONNECTION_STRING must be a postgres:// URL")
	}
	// Both connections get their own unique, nonempty application_name,
	// so neither result can be empty or appear anywhere else in the
	// response by chance.
	runID := fmt.Sprintf("%d_%d", os.Getpid(), time.Now().UnixNano())
	withAppName := func(name string) string {
		v := *u
		q := v.Query()
		q.Set("application_name", name)
		v.RawQuery = q.Encode()
		return v.String()
	}
	defaultMarker := "ghsa_cjg3_default_" + runID
	inlineMarker := "ghsa_cjg3_inline_" + runID
	defaultConnStr := withAppName(defaultMarker)
	inline := withAppName(inlineMarker)
	defaultResult := strings.ToUpper(defaultMarker)
	inlineResult := strings.ToUpper(inlineMarker)

	dbClient := database.NewClientWithConnectionString(defaultConnStr, nil)
	t.Cleanup(dbClient.Close)
	if err := dbClient.ConnectTo(defaultConnStr); err != nil {
		t.Fatalf("failed to connect to the test database: %v", err)
	}

	// Each query below was routed to the inline target by the removed
	// parser. Where the inline string sits in a comment the statement is
	// valid SQL with or without it, so it must run and return the default
	// connection's result. The "database ..." prefix form cannot be
	// written that way, so it must reach PostgreSQL and fail there.
	const probe = "SELECT upper(current_setting('application_name')) AS app"
	tests := []struct {
		name    string
		query   string
		wantRun bool
	}{
		{"at", probe + " /* at " + inline + " */", true},
		{"from", probe + " /* from " + inline + " */", true},
		{"set default", probe + " /* set default database to " + inline + " */", true},
		{"switch to", probe + " /* switch to " + inline + " */", true},
		{"database prefix", "database " + inline + " " + probe, false},
	}

	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			// In the prefix form the inline string is code rather than a
			// comment, so a URL that trips the read-only guard (a password
			// containing ';', for example) would be rejected before reaching
			// PostgreSQL, and the rejection logged with the full statement,
			// credentials included.
			if !tt.wantRun && validateReadOnlyQuery(tt.query) != nil {
				t.Skip("the test connection string trips the read-only guard")
			}

			resp, err := QueryDatabaseTool(dbClient).Handler(map[string]any{"query": tt.query})
			if err != nil {
				t.Fatalf("handler returned error: %v", err)
			}
			var sb strings.Builder
			for _, c := range resp.Content {
				sb.WriteString(c.Text)
			}
			text := sb.String()
			// Never print the inline string: it carries the test
			// database's credentials.
			redacted := strings.ReplaceAll(text, inline, "<inline>")

			if dbClient.GetPoolFor(inline) != nil {
				t.Fatalf("a pool was opened for the inline connection string")
			}
			if strings.Contains(text, inlineResult) {
				t.Fatalf("query ran on the inline target: %q", redacted)
			}
			if tt.wantRun {
				if resp.IsError {
					t.Fatalf("query failed: %q", redacted)
				}
				if !strings.Contains(text, defaultResult) {
					t.Fatalf("query did not run on the default connection: %q", redacted)
				}
			} else if !resp.IsError || !strings.Contains(text, "Error executing query") {
				t.Fatalf("query did not reach PostgreSQL: %q", redacted)
			}
		})
	}
}

// TestQueryDatabase_TSVTypesAndNull checks, against a live database, that
// query_database passes each column's type to the TSV formatter, so that
// date, time and timestamp values read as PostgreSQL writes them, and that
// NULL is told apart from an empty string. No database objects are created.
func TestQueryDatabase_TSVTypesAndNull(t *testing.T) {
	connStr := os.Getenv("TEST_PGEDGE_POSTGRES_CONNECTION_STRING")
	if connStr == "" {
		t.Skip("TEST_PGEDGE_POSTGRES_CONNECTION_STRING not set, skipping live database test")
	}

	dbClient := database.NewClientWithConnectionString(connStr, nil)
	t.Cleanup(dbClient.Close)
	if err := dbClient.ConnectTo(connStr); err != nil {
		t.Fatalf("failed to connect to the test database: %v", err)
	}

	query := `SELECT '2026-11-10'::date AS d, '0044-03-15 BC'::date AS bc,
	'infinity'::date AS inf, '14:30:00.123456'::time AS t,
	'2026-11-10 14:30:00.123456'::timestamp AS ts,
	'2026-11-10 14:30:00.123456+00'::timestamptz AS tstz,
	NULL::text AS n, ''::text AS e, 'a\b'::text AS b`
	resp, err := QueryDatabaseTool(dbClient).Handler(map[string]any{"query": query})
	if err != nil {
		t.Fatalf("handler returned error: %v", err)
	}
	var sb strings.Builder
	for _, c := range resp.Content {
		sb.WriteString(c.Text)
	}
	text := sb.String()
	if resp.IsError {
		t.Fatalf("query failed: %s", text)
	}

	// timestamptz is written in the server process's local time zone, so
	// only its shape is fixed
	row := regexp.MustCompile(`(?m)^2026-11-10\t0044-03-15 BC\tinfinity\t` +
		`14:30:00\.123456\t2026-11-10 14:30:00\.123456\t` +
		`2026-11-1[01] \d\d:\d\d:00\.123456[+-]\d\d(:\d\d){0,2}\t` +
		`\\N\t\ta\\\\b$`)
	if !row.MatchString(text) {
		t.Fatalf("unexpected TSV row in:\n%s", text)
	}
}
