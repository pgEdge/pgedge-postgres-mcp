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
	"fmt"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5"

	"pgedge-postgres-mcp/internal/database"
	"pgedge-postgres-mcp/internal/logging"
	"pgedge-postgres-mcp/internal/mcp"
	"pgedge-postgres-mcp/internal/sqltext"
)

// CountRowsTool creates the count_rows tool for lightweight row counting
func CountRowsTool(dbClient *database.Client) Tool {
	return Tool{
		Definition: mcp.Tool{
			Name:        "count_rows",
			Annotations: readOnlyAnnotations(false),
			Description: `Get the row count of a table with optional filtering. Use this tool instead of running SELECT COUNT(*) through psql or shell commands — it provides efficient counting with proper access control.

<usecase>
Use count_rows to efficiently determine data volume:
- Check total row count before querying large tables
- Verify filter conditions match expected number of rows
- Plan query strategies based on data size
- Validate data existence without fetching rows
</usecase>

<examples>
✓ count_rows(table="orders") → Total orders in database
✓ count_rows(table="orders", schema="sales") → Orders in sales schema
✓ count_rows(table="orders", where="status = 'pending'") → Pending orders only
✓ count_rows(table="users", where="created_at > '2024-01-01'") → Recent users
</examples>

<important>
- Much more efficient than SELECT * with LIMIT for checking data volume
- Use this before query_database to plan appropriate LIMIT values
- WHERE clause is optional - omit for total count
- WHERE clause must be a simple filter predicate against the named table:
  its columns, literals, operators, casts and a few built-in functions such
  as lower(), coalesce() and date_trunc(). Subqueries and other function
  calls are rejected; use query_database for anything that needs one
- Returns a single integer count - minimal token usage
</important>`,
			InputSchema: mcp.InputSchema{
				Type: "object",
				Properties: map[string]any{
					"table": map[string]any{
						"type":        "string",
						"description": "Name of the table to count rows from",
					},
					"schema": map[string]any{
						"type":        "string",
						"description": "Schema name (default: public)",
						"default":     "public",
					},
					"where": map[string]any{
						"type":        "string",
						"description": "Optional WHERE clause condition (without the WHERE keyword). Must be a simple filter predicate on the table's columns; subqueries and most function calls are rejected. Example: \"status = 'active' AND created_at > '2024-01-01'\"",
					},
				},
				Required: []string{"table"},
			},
		},
		Handler: func(args map[string]any) (mcp.ToolResponse, error) {
			table, ok := args["table"].(string)
			if !ok || table == "" {
				return mcp.NewToolError("Missing or invalid 'table' parameter")
			}

			// Get schema, default to public
			schema := "public"
			if s, ok := args["schema"].(string); ok && s != "" {
				schema = s
			}

			// Get optional WHERE clause. The condition is interpolated into
			// the count query, so it is screened with the same guard as any
			// other caller-supplied SQL. This tool always counts inside a
			// read-only transaction, so the guard applies whether or not the
			// connection permits writes elsewhere.
			//
			// validateReadOnlyQuery only recognises constructs that escape
			// read-only mode; an arbitrary boolean subquery is ordinary
			// legal SQL and is invisible to it. count_rows's where is
			// documented and intended as a simple predicate against the
			// named table, so validateCountRowsWhereClause additionally
			// rejects a subquery and any function call outside a short list
			// of built-ins, which closes the cross-table blind injection
			// vectors reported in issue #200 and GHSA-v7qq-mq6v-4f63:
			// without it, a where
			// clause let a caller run a boolean- or error-based oracle
			// against any table the connected role can read, not just the
			// one named in the call. query_database and execute_explain are
			// unaffected; their entire purpose is running arbitrary SQL,
			// subqueries included.
			whereClause := ""
			if w, ok := args["where"].(string); ok && w != "" {
				if err := validateReadOnlyQuery(w); err != nil {
					logging.Warn("read_only_query_rejected",
						"database", dbClient.DisplayName(),
						"tool", "count_rows",
						"reason", err.Error(),
						"statement", w,
					)
					return mcp.NewToolError(err.Error())
				}
				if err := validateCountRowsWhereClause(w); err != nil {
					logging.Warn("count_rows_where_clause_rejected",
						"database", dbClient.DisplayName(),
						"tool", "count_rows",
						"reason", err.Error(),
						"statement", w,
					)
					return mcp.NewToolError(err.Error())
				}
				whereClause = w
			}

			// Get connection
			connStr := dbClient.GetDefaultConnection()
			if !dbClient.IsMetadataLoadedFor(connStr) {
				if err := dbClient.LoadMetadataFor(connStr); err != nil {
					return mcp.NewToolError(fmt.Sprintf("Failed to load database metadata: %v", err))
				}
			}

			pool := dbClient.GetPoolFor(connStr)
			if pool == nil {
				return mcp.NewToolError(fmt.Sprintf("Connection pool not found for: %s", dbClient.DisplayName()))
			}

			// Build the COUNT query with proper quoting
			var sqlQuery string
			if whereClause != "" {
				sqlQuery = fmt.Sprintf(`SELECT COUNT(*) FROM %s.%s WHERE %s`,
					quoteIdentifier(schema),
					quoteIdentifier(table),
					whereClause)
			} else {
				sqlQuery = fmt.Sprintf(`SELECT COUNT(*) FROM %s.%s`,
					quoteIdentifier(schema),
					quoteIdentifier(table))
			}

			// Execute in a read-only transaction. The access mode is set on
			// the BEGIN itself rather than by a following statement, so there
			// is no window in which the transaction is writable.
			ctx := context.Background()
			tx, err := pool.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
			if err != nil {
				return mcp.NewToolError(fmt.Sprintf("Failed to begin transaction: %v", err))
			}

			committed := false
			defer func() {
				if r := recover(); r != nil {
					_ = tx.Rollback(ctx) //nolint:errcheck // Best effort cleanup on panic
					panic(r)
				}
				if !committed {
					_ = tx.Rollback(ctx) //nolint:errcheck // rollback in defer after commit is expected to fail
				}
			}()

			// The where-clause checks scan string literals the way
			// PostgreSQL does with standard_conforming_strings on, where a
			// backslash in '...' is an ordinary character. A role or
			// database that sets it off would make the server end a literal
			// somewhere other than where the checks think it ends, and
			// whatever lies between would be run as code without having
			// been checked, so it is forced on for this transaction.
			if whereClause != "" {
				if _, err := tx.Exec(ctx, "SET LOCAL standard_conforming_strings = on"); err != nil {
					return mcp.NewToolError(fmt.Sprintf("Failed to set standard_conforming_strings: %v", err))
				}
			}

			var count int64
			err = tx.QueryRow(ctx, sqlQuery).Scan(&count)
			if err != nil {
				return mcp.NewToolError(fmt.Sprintf("SQL Query:\n%s\n\nError: %v", sqlQuery, err))
			}

			if err := tx.Commit(ctx); err != nil {
				return mcp.NewToolError(fmt.Sprintf("Failed to commit transaction: %v", err))
			}
			committed = true

			// Log execution
			logging.Info("count_rows_executed",
				"schema", schema,
				"table", table,
				"has_where", whereClause != "",
				"count", count,
			)

			// Build response
			var sb strings.Builder
			fmt.Fprintf(&sb, "Database: %s\n\n", dbClient.DisplayName())
			fmt.Fprintf(&sb, "SQL Query:\n%s\n\n", sqlQuery)
			fmt.Fprintf(&sb, "Count: %d", count)

			return mcp.NewToolSuccess(sb.String())
		},
	}
}

// quoteIdentifier quotes a SQL identifier to prevent injection
func quoteIdentifier(name string) string {
	// Double any existing double quotes and wrap in double quotes
	escaped := strings.ReplaceAll(name, `"`, `""`)
	return `"` + escaped + `"`
}

// subqueryPattern matches a bare SELECT or TABLE keyword — the two
// constructs PostgreSQL's grammar allows to start a row-returning
// "simple_select" that can appear as a parenthesised subquery. TABLE
// tablename is shorthand for SELECT * FROM tablename and reads exactly the
// same data; a where clause of "(TABLE other_table) = value" leaks another
// table's contents through the same boolean oracle as "(SELECT ... FROM
// other_table) = value" without the word SELECT ever appearing. VALUES is
// the grammar's third alternative but is deliberately not blocked here: it
// cannot itself reference a table (VALUES (...) admits no FROM clause, so
// it can only construct a literal row, not read one), and unlike SELECT and
// TABLE it is not a fully reserved keyword in PostgreSQL — it can
// legitimately be an unquoted column name — so banning it would risk
// rejecting a genuine predicate for no security benefit.
//
// Checked against the comment-stripped, literal-blanked residue produced
// by stripSQLNoise, so a literal string such as 'select this row' cannot
// trigger a false rejection, and a comment cannot be used to split either
// keyword to slip past.
var subqueryPattern = regexp.MustCompile(`(?i)\b(SELECT|TABLE)\b`)

// validateCountRowsWhereClause rejects a where clause that could read from
// anything other than the table named in the call.
//
// count_rows's where parameter is documented as a simple filter predicate
// against the named table (see the tool's own examples: "status = 'active'
// AND created_at > '2024-01-01'"). Without these checks it lets a caller run
// a boolean- or error-based blind-injection oracle against any table the
// connected role can read, not only the one named in the call, which is
// what issue #200 (GHSA-fhv3-x3jh-grj7) and GHSA-v7qq-mq6v-4f63 reported.
//
// Two routes can reach another table from inside a predicate: a subquery,
// and a function call. The first is refused by subqueryPattern. The second
// cannot be refused by naming the dangerous functions, because PostgreSQL
// ships several that read a table or run a query given as a string
// (table_to_xml, query_to_xml, cursor_to_xml and friends) and an extension
// or a DBA can add any number more; so every call is refused except to a
// short list of built-in functions that only transform their arguments.
// See validateWhereFunctionCalls for the rules.
//
// Restricting bare identifiers to the named table's columns would add
// nothing: once subqueries and function calls are gone, an unqualified name
// can only resolve to a column of the table in the FROM clause (or to a
// parameterless SQL function such as CURRENT_USER), and a qualified one
// naming any other relation fails with "missing FROM-clause entry".
//
// query_database and execute_explain do not call this: their entire
// purpose is running arbitrary SQL, and validateReadOnlyQuery is the only
// guard applicable there.
func validateCountRowsWhereClause(where string) error {
	residue, _ := stripSQLNoise(where)
	if subqueryPattern.MatchString(residue) {
		return fmt.Errorf(
			"where clause rejected: subqueries are not permitted; " +
				"count_rows only accepts a simple filter predicate " +
				"against the named table (use query_database for " +
				"anything that needs a subquery)")
	}
	return validateWhereFunctionCalls(residue)
}

// parenKeywords are the keywords that may be followed by an opening
// parenthesis without that parenthesis being a function call. Every entry
// is either fully reserved or a column-name keyword in PostgreSQL
// (pg_get_keywords() catcode R or C), and neither kind can be used,
// unqualified, as a function name; so "in (" or "row (" is always the
// keyword. Type/function-name keywords such as LIKE, ILIKE, SIMILAR and IS
// are deliberately absent, because pg_catalog has functions of those names
// and "like('a', 'b')" is a call.
var parenKeywords = map[string]bool{
	"and": true, "or": true, "not": true, "in": true,
	"any": true, "all": true, "some": true,
	"cast": true, "row": true, "between": true,
	"symmetric": true, "asymmetric": true,
	"case": true, "when": true, "then": true, "else": true,
	"distinct": true, "from": true, "to": true, "values": true,
}

// whereAllowedFunctions are the functions a where clause may call. Each is
// a built-in that computes its result from its arguments alone and never
// reads a table, runs a query or touches the file system. A call is only
// accepted unqualified; a schema-qualified one is always refused. An
// unqualified name can still resolve to a same-named function in another
// schema on search_path with a closer argument match, but only one that
// already exists: the count runs in a read-only transaction, so the caller
// cannot create one, and planting one needs a role able to create
// functions, which is outside this tool's threat model.
var whereAllowedFunctions = map[string]bool{
	// String functions.
	"lower": true, "upper": true, "length": true, "char_length": true,
	"character_length": true, "octet_length": true, "trim": true,
	"btrim": true, "ltrim": true, "rtrim": true, "substr": true,
	"substring": true, "position": true, "strpos": true, "left": true,
	"right": true, "replace": true, "concat": true,
	// Conditional expressions.
	"coalesce": true, "nullif": true, "greatest": true, "least": true,
	// Numeric functions.
	"abs": true, "round": true, "ceil": true, "ceiling": true,
	"floor": true, "trunc": true, "mod": true,
	// Date and time functions.
	"now": true, "age": true, "date_trunc": true, "date_part": true,
	"extract": true, "to_char": true, "to_date": true,
	"to_timestamp": true,
}

// whereToken is one lexical token of a where clause's residue.
type whereToken struct {
	text string
	// word is true for an unquoted identifier or keyword.
	word bool
	// quoted is true for the placeholder that stripSQLNoise leaves in
	// place of a quoted identifier ("").
	quoted bool
}

// tokeniseWhereResidue splits the residue produced by stripSQLNoise into
// words, quoted-identifier and string-literal placeholders, and single
// punctuation characters, discarding whitespace as sqltext.IsSpace defines
// it. "::" is kept as one token.
func tokeniseWhereResidue(residue string) []whereToken {
	var toks []whereToken
	i := 0
	for i < len(residue) {
		c := residue[i]
		switch {
		case sqltext.IsSpace(c):
			i++
		case isWhereWordStart(c):
			j := i + 1
			for j < len(residue) && isWhereWordByte(residue[j]) {
				j++
			}
			toks = append(toks, whereToken{text: residue[i:j], word: true})
			i = j
		case c == '"' && i+1 < len(residue) && residue[i+1] == '"':
			toks = append(toks, whereToken{text: `""`, quoted: true})
			i += 2
		case c == ':' && i+1 < len(residue) && residue[i+1] == ':':
			toks = append(toks, whereToken{text: "::"})
			i += 2
		default:
			toks = append(toks, whereToken{text: residue[i : i+1]})
			i++
		}
	}
	return toks
}

// isWherePatternOperator reports whether the LIKE or ILIKE at toks[i] is the
// pattern-matching operator rather than a call to the pg_catalog function of
// the same name. It is the operator when an operand comes before it,
// optionally followed by NOT, as in "name LIKE ('A%')" or "name NOT ILIKE
// ('a%')"; at the start of the clause, or after an operator, a comma, an
// opening parenthesis or a keyword, it is a call. The parenthesis after the
// operator is still scanned, so a disallowed call inside it is refused.
func isWherePatternOperator(toks []whereToken, i int) bool {
	name := strings.ToLower(toks[i].text)
	if name != "like" && name != "ilike" {
		return false
	}
	j := i - 1
	if j >= 0 && toks[j].word && strings.EqualFold(toks[j].text, "not") {
		j--
	}
	if j < 0 {
		return false
	}
	switch p := toks[j]; {
	case p.quoted:
		return true
	case p.word:
		return !parenKeywords[strings.ToLower(p.text)]
	default:
		return p.text == "'" || p.text == ")" || p.text == "]"
	}
}

// isWhereKeywordSyntax reports whether the unqualified word at toks[i],
// followed by an opening parenthesis, is one of the keywords that are only
// followed by a parenthesis as part of PostgreSQL's own syntax rather than
// a function call (issue #319). These are not in parenKeywords, because
// each is either a keyword only in one position or a word that can also be
// an unquoted column name, which would confuse isWherePatternOperator:
//
//   - TIMESTAMP, TIME and INTERVAL are column-name keywords, which gram.y
//     never accepts as an unqualified function name, so "TIMESTAMP(0)
//     '...'" is a literal with a precision; "timestamp(x)" on its own is
//     a syntax error, and the function is reachable only quoted or
//     schema-qualified, which the caller already refuses.
//   - ZONE is an unreserved keyword and so can name a function: "x AT
//     TIME ZONE zone('UTC')" calls zone(). Only straight after AT TIME
//     does the parenthesis belong to the keyword.
//   - OVERLAPS is a type/function-name keyword, so "overlaps(a, b, c, d)"
//     calls the function. The operator always follows the closing
//     parenthesis of a row, and there a call is a syntax error.
//
// The contents of the parenthesis are still scanned by the caller.
func isWhereKeywordSyntax(toks []whereToken, i int) bool {
	isWord := func(j int, word string) bool {
		return j >= 0 && toks[j].word && strings.EqualFold(toks[j].text, word)
	}
	switch strings.ToLower(toks[i].text) {
	case "timestamp", "time", "interval":
		return true
	case "zone":
		return isWord(i-1, "time") && isWord(i-2, "at")
	case "overlaps":
		return i >= 1 && toks[i-1].text == ")"
	default:
		return false
	}
}

// isWhereWordStart reports whether c can begin an unquoted identifier or a
// number. Non-ASCII bytes are treated as identifier characters, as
// PostgreSQL does, so that a non-ASCII function name is still seen as one.
func isWhereWordStart(c byte) bool {
	return c == '_' || c >= 0x80 ||
		(c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') ||
		(c >= '0' && c <= '9')
}

// isWhereWordByte reports whether c can continue an unquoted identifier.
func isWhereWordByte(c byte) bool {
	return isWhereWordStart(c) || c == '$'
}

// validateWhereFunctionCalls rejects any function call in a where clause's
// residue other than an unqualified call to one of whereAllowedFunctions.
//
// Every opening parenthesis is examined. One that follows a word or a quoted
// identifier is a call, with four exceptions: the word is one of
// parenKeywords, which introduce a parenthesised expression rather than
// call anything; the word is a keyword that isWhereKeywordSyntax or
// isWherePatternOperator shows is not a call where it stands, such as
// "TIMESTAMP(0)" or "AT TIME ZONE ("; the parenthesis holds a type
// modifier, as in "::varchar(10)" or "CAST(x AS numeric(10, 2))",
// recognised by the name following "::" or AS; or the word is an allowed
// function written without a schema. A quoted name is never accepted outside a type, because
// "\"table_to_xml\"(...)" is as much a call as the unquoted form, and a
// qualified name never is either, so "pg_catalog.lower(...)" and
// "x.in(...)" are both refused.
//
// Because whitespace and comments are discarded before the check, neither
// "table_to_xml (" nor "table_to_xml/**/(" escapes it.
//
// PostgreSQL also accepts a call written in attribute notation, "x.f" for
// "f(x)", which has no parenthesis after the name. After a parenthesised
// expression or a subscript it applies to any value, so
// "('server_version').current_setting" is current_setting('server_version')
// and "arr[1].f" is f(arr[1]); a name, or a quoted name, after ")." or "]."
// is therefore always refused, even though that also refuses a field
// selection such as "(composite_col).field". A name after a plain name is
// refused too, unless the whole dotted name is a type after "::" or AS:
// "tablename.f" runs f(tablename) when the table has no column f, and a
// function taking the table's row type can read any other table. That also
// refuses a table-qualified column such as "orders.status", which can always
// be written unqualified, since the count reads only the one table.
func validateWhereFunctionCalls(residue string) error {
	toks := tokeniseWhereResidue(residue)
	for i, tok := range toks {
		if tok.text == "." {
			if err := checkWhereAttributeNotation(toks, i); err != nil {
				return err
			}
			continue
		}
		if tok.text != "(" || i == 0 {
			continue
		}
		prev := toks[i-1]
		// A parenthesis straight after a string literal (whose placeholder
		// ends in ' or $) is never valid SQL except as a call whose name
		// carries a UESCAPE clause: PostgreSQL attaches UESCAPE '!',
		// E'!' or $$!$$ to the U&"..." identifier before it, so
		// U&"table_to_xml" UESCAPE '!'(...) calls table_to_xml.
		if prev.text == "'" || prev.text == "$" {
			return whereFunctionCallError("a function name with a UESCAPE clause")
		}
		if !prev.word && !prev.quoted {
			continue
		}

		// Walk back over a qualified name (a.b.c) to the token before it.
		nameStart := i - 1
		for nameStart >= 2 && toks[nameStart-1].text == "." &&
			(toks[nameStart-2].word || toks[nameStart-2].quoted) {
			nameStart -= 2
		}
		qualified := nameStart < i-1
		if isWhereTypeName(toks, nameStart) {
			continue
		}

		name := strings.ToLower(prev.text)
		if prev.word && !qualified &&
			(parenKeywords[name] || whereAllowedFunctions[name] ||
				isWherePatternOperator(toks, i-1) ||
				isWhereKeywordSyntax(toks, i-1)) {
			continue
		}

		display := prev.text
		if prev.quoted {
			display = "a quoted function name"
		} else if qualified {
			display = "a schema-qualified call to " + prev.text
		}
		return whereFunctionCallError(display)
	}
	return nil
}

// checkWhereAttributeNotation rejects the "." at toks[i] when it applies a
// name to a parenthesised expression or a subscript, as in "(x).f" or
// "a[1].f", which PostgreSQL runs as the function call f(x) or f(a[1]).
func checkWhereAttributeNotation(toks []whereToken, i int) error {
	if i == 0 || i+1 >= len(toks) {
		return nil
	}
	next := toks[i+1]
	if !next.word && !next.quoted {
		return nil
	}
	before := toks[i-1]
	switch {
	case before.text == ")" || before.text == "]":
		// "(x).f" or "a[1].f", which run f(x) or f(a[1]).
	case before.quoted || (before.word && (before.text[0] < '0' || before.text[0] > '9')):
		// "t.f" or "s.t.f": a qualified column, or f(t) when t has no
		// column f. Only a dotted type name after :: or AS is accepted;
		// a word starting with a digit is the integer part of a number.
		start := i - 1
		for start >= 2 && toks[start-1].text == "." &&
			(toks[start-2].word || toks[start-2].quoted) {
			start -= 2
		}
		if isWhereTypeName(toks, start) {
			return nil
		}
		return fmt.Errorf(
			"where clause rejected: the dotted name %s.%s is not "+
				"permitted, because PostgreSQL can run it as a function "+
				"call; refer to the table's columns without a table or "+
				"schema name", before.text, next.text)
	default:
		return nil
	}
	display := "attribute notation ." + next.text
	if next.quoted {
		display = "attribute notation with a quoted name"
	}
	return whereFunctionCallError(display)
}

// whereFunctionCallError returns the error reported for a function call
// that a where clause may not make, describing the call as display.
func whereFunctionCallError(display string) error {
	return fmt.Errorf(
		"where clause rejected: function call (%s) is not "+
			"permitted; count_rows only accepts a simple filter "+
			"predicate against the named table, using its columns, "+
			"literals, operators and a small set of built-in "+
			"functions such as lower(), coalesce() and date_trunc() "+
			"(use query_database for anything else)", display)
}

// isWhereTypeName reports whether the name starting at toks[start] is a type
// name, which it is when it directly follows "::" or the AS of a CAST.
// "character varying", "char varying", "bit varying" and "national
// character varying" are the multi-word types that take a modifier after a
// second word, and are recognised by stepping back over their first word.
func isWhereTypeName(toks []whereToken, start int) bool {
	if start >= 1 && toks[start].word &&
		strings.EqualFold(toks[start].text, "varying") {
		switch strings.ToLower(toks[start-1].text) {
		case "character", "char", "bit":
			start--
			if start >= 1 && strings.EqualFold(toks[start-1].text, "national") {
				start--
			}
		}
	}
	if start == 0 {
		return false
	}
	before := toks[start-1]
	return before.text == "::" ||
		(before.word && strings.EqualFold(before.text, "as"))
}
