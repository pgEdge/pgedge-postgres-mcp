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

import "testing"

// TestValidateCountRowsWhereClause_AllowsSimplePredicates confirms that
// every filter shown in the tool's own documented examples, plus other
// ordinary predicate shapes, still passes.
func TestValidateCountRowsWhereClause_AllowsSimplePredicates(t *testing.T) {
	cases := []string{
		"",
		"status = 'pending'",
		"created_at > '2024-01-01'",
		"status = 'active' AND created_at > '2024-01-01'",
		"status IN ('a', 'b', 'c')",
		// LIKE and ILIKE with a parenthesised pattern are the operators,
		// not calls to the like() and ilike() functions.
		"name LIKE ('A%')",
		// Decimal numbers are not dotted names.
		"price > 9.99 AND weight < 0.5",
		"name ILIKE ('a%')",
		"name NOT LIKE ('A%')",
		`"Name" ILIKE ('a%')`,
		"lower(name) LIKE ('a%')",
		"'abc' LIKE ('a%')",
		// A Unicode-escaped column name with a UESCAPE clause.
		`U&"st!0061tus" UESCAPE '!' = 'x'`,
		"name LIKE 'A%'",
		"price BETWEEN 10 AND 100",
		"deleted_at IS NULL",
		"NOT (status = 'archived')",
		// A string literal that merely contains the word "select" must not
		// trip the check; stripSQLNoise blanks literals before matching.
		"description = 'please select an option'",
		"notes = 'a select-box widget'",
		// VALUES is deliberately not blocked: it cannot reference a table
		// (no FROM clause is legal in a VALUES construct, so it can only
		// build a literal row, never read one) and, unlike SELECT and
		// TABLE, it is not fully reserved in PostgreSQL — it can
		// legitimately be an unquoted column name.
		"values = 5",
		"values > 0 AND values < 100",
		"(VALUES (1)) IS NOT NULL",
		// A quoted identifier literally named "table" (the only way to use
		// that word as an identifier, since TABLE is fully reserved) must
		// not trip the check either: stripSQLNoise blanks quoted
		// identifiers the same way it blanks string literals.
		`"table" = 'active'`,
		// Allowed built-in functions, keywords that take a parenthesised
		// operand, and type modifiers (GHSA-v7qq-mq6v-4f63).
		"lower(email) = 'jane.doe@example.com'",
		"LOWER (email) LIKE '%@example.com'",
		"coalesce(discount, 0) > 5",
		"date_trunc('day', created_at) = '2024-01-01'",
		"EXTRACT(year FROM created_at) = 2024",
		"substring(code FROM 1 FOR 2) = 'GB'",
		"price::numeric(10, 2) > 9.99",
		"CAST(price AS numeric(10, 2)) > 9.99",
		"name::character varying(10) = 'x'",
		"name::pg_catalog.varchar(10) = 'x'",
		"id = ANY ('{1,2,3}')",
		"ROW(a, b) = ROW(1, 2)",
		"price BETWEEN (1) AND (10)",
		"status IS DISTINCT FROM ('x')",
		"status NOT IN ('a') AND (deleted_at IS NULL OR (archived))",
		"created_at > now() - interval '1 day'",
		"created_at > CURRENT_DATE",
		// A dot after a bracket that is not attribute notation, and a
		// subscript on its own.
		"(price) > .5",
		"tags[1] = 'x' AND price * (1 + .5) > 10",
		// Vertical tab and carriage return are whitespace, as in scan.l.
		"status\v=\v'a' --\r AND id > 0",
		// A precision on a TIMESTAMP, TIME or INTERVAL literal, AT TIME
		// ZONE with a parenthesised zone, and OVERLAPS between two rows
		// are keyword syntax, not calls (issue #319).
		"created_at > TIMESTAMP(0) '2026-01-01 00:00:00'",
		"created_at > timestamp (0) WITH TIME ZONE '2026-01-01 00:00:00+00'",
		"start_time > TIME(3) '12:00:00'",
		"duration < INTERVAL(0) '90 seconds'",
		"created_at AT TIME ZONE ('UTC') > '2026-01-01'",
		"created_at at/**/time zone (lower('UTC')) > '2026-01-01'",
		"(start_at, end_at) OVERLAPS ('2026-01-01'::date, '2026-02-01'::date)",
		"(start_at, end_at) overlaps ROW('2026-01-01'::date, '2026-02-01'::date)",
		// OVERLAPS is accepted after any closing parenthesis, not only a
		// row's: after a call such as lower(x), PostgreSQL rejects it as
		// a syntax error, so nothing can be called there.
		"lower(name) overlaps (start_at, end_at)",
		// Columns named time and zone, which PostgreSQL allows unquoted,
		// are still operands before LIKE.
		"time LIKE ('12%') AND zone ILIKE ('utc')",
	}

	for _, where := range cases {
		if err := validateCountRowsWhereClause(where); err != nil {
			t.Errorf("where=%q: expected no error, got: %v", where, err)
		}
	}
}

// TestValidateCountRowsWhereClause_RejectsSubqueries confirms that every
// subquery shape used in the issue #200 proof-of-concept, plus a few
// evasion attempts, is rejected.
func TestValidateCountRowsWhereClause_RejectsSubqueries(t *testing.T) {
	cases := []string{
		// The exact boolean-blind cross-table oracle from issue #200.
		"1=1 AND (SELECT COUNT(*) FROM customers WHERE email = 'alice@example.com') = 1",
		// The exact error-based blind oracle from issue #200.
		"1=1 AND CAST((CASE WHEN (SELECT substr(email,1,1) FROM customers WHERE id=1) = 'a' THEN '1' ELSE 'not-a-number' END) AS int) = 1",
		// EXISTS is itself a subquery.
		"EXISTS (SELECT 1 FROM secret_table)",
		// Case-insensitivity.
		"1=1 and (select 1 from secret_table) is not null",
		"1=1 AND (SeLeCt 1 FROM secret_table) IS NOT NULL",
		// A line comment preceding the keyword must not hide it.
		"1=1 AND (-- comment\nSELECT 1 FROM secret_table) IS NOT NULL",
		// TABLE tablename is PostgreSQL shorthand for SELECT * FROM
		// tablename and reads exactly the same data — confirmed directly
		// against a live server: "(TABLE secret_table) = value" leaks a
		// single-column table's contents through the same boolean oracle
		// as a SELECT-based subquery, with the word SELECT never
		// appearing anywhere in the clause. This was a real gap in an
		// earlier version of this check.
		"(TABLE secret_table) = true",
		"1=1 AND (TABLE secret_table) IS NOT NULL",
		"1 = (table secret_table limit 1)",
		// A carriage return ends a line comment, exposing the subquery.
		"1=1 --\r AND (SELECT 1 FROM secret_table) IS NOT NULL",
	}

	for _, where := range cases {
		if err := validateCountRowsWhereClause(where); err == nil {
			t.Errorf("where=%q: expected a rejection, got none", where)
		}
	}
}

// TestValidateCountRowsWhereClause_RejectsFunctionCalls confirms that a
// function call is rejected unless it is an unqualified call to an allowed
// built-in. table_to_xml and query_to_xml take the table or query as a
// string literal, so they read another table without SELECT or TABLE ever
// appearing in the residue (GHSA-v7qq-mq6v-4f63).
func TestValidateCountRowsWhereClause_RejectsFunctionCalls(t *testing.T) {
	cases := []string{
		// The reported oracle.
		"table_to_xml('customers', true, false, '')::text LIKE '%guess%'",
		"query_to_xml('select 1', true, false, '')::text LIKE '%1%'",
		"TABLE_TO_XML('customers', true, false, '') IS NOT NULL",
		// Whitespace or a comment between the name and the parenthesis.
		"table_to_xml ('customers', true, false, '') IS NOT NULL",
		"table_to_xml/**/('customers', true, false, '') IS NOT NULL",
		"table_to_xml -- c\n('customers', true, false, '') IS NOT NULL",
		// Schema-qualified calls, including to an allowed name.
		"pg_catalog.table_to_xml('customers', true, false, '') IS NOT NULL",
		"pg_catalog.lower(email) = 'x'",
		`"pg_catalog".lower(email) = 'x'`,
		"x.in(1)",
		// Quoted and Unicode-escaped function names.
		`"table_to_xml"('customers', true, false, '') IS NOT NULL`,
		`U&"table_to_xml"('customers', true, false, '') IS NOT NULL`,
		// A UESCAPE clause belongs to the identifier before it, so its
		// literal must not hide the parenthesis that follows.
		`U&"table_to_xml" UESCAPE '!'('pg_catalog.pg_roles', true, false, '')::text LIKE '%postgres%'`,
		`U&"table_to_xml"/**/uescape/**/'!'('customers', true, false, '') IS NOT NULL`,
		`U&"t!0061ble_to_xml" UESCAPE '!'('customers', true, false, '') IS NOT NULL`,
		`U&"table_to_xml" UESCAPE E'!'('customers', true, false, '') IS NOT NULL`,
		`U&"table_to_xml" UESCAPE $$!$$('customers', true, false, '') IS NOT NULL`,
		`U&"table_to_xml" UESCAPE $q$!$q$('customers', true, false, '') IS NOT NULL`,
		`U&"table_to_xml" UESCAPE U&'!'('customers', true, false, '') IS NOT NULL`,
		// A call nested in the pattern operand of LIKE, and like() called
		// as a function rather than used as an operator.
		"name LIKE (table_to_xml('customers', true, false, '')::text)",
		"NOT like('a', 'b')",
		"1 = 1 AND like('a', 'b')",
		// Nested inside an allowed function or after a type name.
		"lower(table_to_xml('customers', true, false, '')::text) LIKE '%x%'",
		"id::int IS DISTINCT FROM length(table_to_xml('c', true, false, '')::text)",
		"(id::int) = cursor_to_xml('c', 1, true, false, '')::text::int",
		// Other functions that read beyond the named table.
		"length(pg_read_file('/etc/hostname')) > 0",
		"current_setting('server_version') LIKE '1%'",
		"xmlexists('//x' PASSING BY VALUE table_to_xml('c', true, false, ''))",
		"1 OPERATOR(pg_catalog.=) 1",
		"like('a', 'b')",
		// A non-ASCII dollar-quote tag that PostgreSQL accepts must not
		// desynchronise the scanner and hide the call from it.
		"$é$'$é$ IS NOT NULL AND table_to_xml($$secret$$,true,false,$$$$)::text LIKE $$%hunter%$$ AND $é$'$é$ IS NOT NULL",
		// Attribute notation: PostgreSQL runs (x).f and a[n].f as f(x)
		// and f(a[n]), with no parenthesis after the name.
		"('server_version').current_setting LIKE '18%'",
		"('server_version') . current_setting LIKE '18%'",
		"('server_version')./**/current_setting LIKE '18%'",
		`('server_version')."current_setting" LIKE '18%'`,
		"(ARRAY['server_version'])[1].current_setting LIKE '18%'",
		"(16385::oid).lo_get = 'x'::bytea",
		// After a table name, PostgreSQL runs t.f as f(t) when t has no
		// column f, which can call a function that reads another table.
		"orders.leak = 'x'",
		"public.orders.leak IS NOT NULL",
		`"orders".leak = 'x'`,
		`orders."leak" = 'x'`,
		"orders . leak = 'x'",
		"(0.1::float8).pg_sleep IS NULL",
		// A carriage return ends a line comment in PostgreSQL, so what
		// follows it is code.
		"1=1 --\r AND table_to_xml('customers', true, false, '')::text LIKE '%x%'",
		// A vertical tab is whitespace between a name and its parenthesis.
		"table_to_xml\v('customers', true, false, '') IS NOT NULL",
		"query_to_xml\v('select 1', true, false, '') IS NOT NULL",
		// Keyword syntax that does not call a function only in one
		// position (issue #319). ZONE and OVERLAPS can name a function,
		// so zone() and overlaps() elsewhere are calls; and timezone()
		// is the function behind AT TIME ZONE, which is not allowed.
		"created_at AT TIME ZONE zone('UTC') > '2026-01-01'",
		"created_at > TIME zone('UTC')",
		"zone('UTC') IS NOT NULL",
		"overlaps(start_at, end_at, '2026-01-01'::date, '2026-02-01'::date)",
		"NOT overlaps(start_at, end_at, start_at, end_at)",
		"timezone('UTC', created_at) > '2026-01-01'",
		// TIMESTAMP, TIME and INTERVAL are only keywords unqualified and
		// unquoted; the quoted or qualified names are calls.
		`"timestamp"(created_at) > '2026-01-01'`,
		"pg_catalog.timestamp(created_at) > '2026-01-01'",
		"pg_catalog.time(created_at) > '12:00'",
		// A call inside the keyword's parentheses is still checked.
		"created_at > TIMESTAMP(length(table_to_xml('c', true, false, '')::text)) '2026-01-01'",
		"created_at AT TIME ZONE (table_to_xml('c', true, false, '')::text) > '2026-01-01'",
		"(start_at, end_at) OVERLAPS (table_to_xml('c', true, false, '')::text::date, end_at)",
	}

	for _, where := range cases {
		if err := validateCountRowsWhereClause(where); err == nil {
			t.Errorf("where=%q: expected a rejection, got none", where)
		}
	}
}

// TestValidateCountRowsWhereClause_SplitCommentIsNotASelect documents why
// "SEL/**/ECT" is rejected for a different reason than the other cases: the
// comment breaks the token into "SEL" and "ECT", neither of which matches
// \bSELECT\b on its own. It is caught anyway because stripSQLNoise inserts
// a separating space in place of the comment, matching how PostgreSQL's own
// lexer treats a comment as a token boundary rather than simple deletion —
// so "SEL/**/ECT" was never a working SELECT keyword to begin with, in this
// guard or in Postgres itself.
func TestValidateCountRowsWhereClause_SplitCommentIsNotASelect(t *testing.T) {
	residue, _ := stripSQLNoise("SEL/**/ECT 1")
	if residue == "SELECT 1" {
		t.Fatalf("comment removal must not merge SEL and ECT into SELECT: got %q", residue)
	}
}
