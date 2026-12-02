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
	"regexp"

	"pgedge-postgres-mcp/internal/sqltext"
)

// This file implements the textual half of the read-only guardrails.
//
// Read-only mode is a guardrail against accidental writes, not a security
// boundary. Every protection it applies runs inside this process or depends
// on a setting that the connected role is entitled to change, and a text
// check can only reject what it recognises. Bypasses are expected: more
// exist than have been found, and no client-side check of SQL text can close
// them all. Closing each one as it is reported is hardening. The security
// boundary is the database: a role holding only the privileges it needs, as
// described in docs/guide/security_mgmt.md, together with row-level security
// and similar controls that PostgreSQL enforces.
//
// This guard is deliberately the weakest of the layers applied to a
// read-only connection, and it must never be the only one. The layers,
// weakest to strongest:
//
//  1. This guard, which inspects statement text and rejects constructs known
//     to escape read-only mode. Being text based it can only ever reject what
//     it recognises.
//  2. The transaction access mode, set atomically with BEGIN by every tool
//     that runs caller-supplied SQL.
//  3. The session default (default_transaction_read_only), applied when a
//     pooled connection is created and re-asserted when it is released.
//  4. Database privileges: a role with INSERT, UPDATE, DELETE and DDL
//     revoked, which no amount of transaction-mode trickery can defeat.
//
// Layers 1 to 3 are the guardrails, and layer 4 is the only genuine
// constraint. Treat additions to this guard as a way of closing known holes
// and generating audit evidence, not as a substitute for layer 4.
//
// In particular, this guard cannot see SQL that is built at runtime. A
// user-defined function that runs a string through PL/pgSQL EXECUTE, or any
// other procedural language, can call dblink or write a file without the
// name ever appearing in the statement text, and no text check can catch
// that. Revoking EXECUTE on dblink, and the write privileges described
// above, from the role the server connects as is the real control.
//
// A structural protection worth more than every pattern below is enforced in
// query_database.go: on a read-only connection, caller SQL is executed
// exclusively through the extended query protocol, which permits precisely
// one statement per message. That removes the statement-smuggling channel
// that made most of these patterns exploitable in the first place.

// readOnlyRejection describes a construct that is refused on a read-only
// connection, together with the reason reported to the caller.
type readOnlyRejection struct {
	pattern *regexp.Regexp
	reason  string
}

// readOnlyRejections lists constructs refused on a read-only connection.
//
// Every pattern is matched against the "residue" of the statement: comments
// removed, and string literals, dollar-quoted blocks and quoted identifiers
// replaced by empty placeholders. Matching the residue means a keyword buried
// in a string literal cannot trigger a rejection, and, more importantly, that
// a comment cannot be used to split a keyword and slip past. Function names
// are matched separately, by readOnlyFunctionRejections, because a quoted
// identifier can name a function but never spells a keyword.
var readOnlyRejections = []readOnlyRejection{
	// Transaction access mode. SET TRANSACTION READ WRITE succeeds whenever
	// the transaction has not yet taken a snapshot, and BEGIN READ WRITE or
	// START TRANSACTION READ WRITE overrides the session default outright.
	{
		pattern: regexp.MustCompile(`(?i)\bREAD\s+WRITE\b`),
		reason:  "read-write transaction mode cannot be requested on a read-only connection",
	},
	// SET SESSION CHARACTERISTICS AS TRANSACTION READ WRITE changes the
	// session default without naming default_transaction_read_only at all.
	{
		pattern: regexp.MustCompile(`(?i)\bSESSION\s+CHARACTERISTICS\b`),
		reason:  "session transaction characteristics cannot be changed on a read-only connection",
	},
	// RESET ALL and DISCARD ALL both clear the session default that is
	// applied when the pooled connection is established.
	{
		pattern: regexp.MustCompile(`(?i)\bRESET\s+ALL\b`),
		reason:  "RESET ALL is not permitted on a read-only connection",
	},
	{
		pattern: regexp.MustCompile(`(?i)\bDISCARD\b`),
		reason:  "DISCARD is not permitted on a read-only connection",
	},
	// Transaction control ends the read-only transaction the server opened,
	// leaving anything that follows to run under different rules. Anchored at
	// the start of the statement because multi-statement input is rejected
	// separately, so these can only appear as the whole statement; that also
	// avoids false positives on unreserved keywords used as identifiers.
	{
		pattern: regexp.MustCompile(`(?i)^\s*(BEGIN|START|COMMIT|END|ROLLBACK|ABORT|SAVEPOINT|RELEASE|PREPARE\s+TRANSACTION)\b`),
		reason:  "transaction control statements are not permitted on a read-only connection",
	},
	// Changing the effective role can pick up privileges the configured role
	// does not have, including a role for which writes were never revoked.
	{
		pattern: regexp.MustCompile(`(?i)\bSESSION\s+AUTHORIZATION\b`),
		reason:  "SET SESSION AUTHORIZATION is not permitted on a read-only connection",
	},
	// ALTER ROLE ... SET and ALTER DATABASE ... SET persist a changed default
	// in the catalogue, surviving restarts. These are catalogue writes and so
	// are already refused by a read-only transaction; they are listed here so
	// that an attempt is reported and logged as a bypass attempt rather than
	// as an incidental permissions error.
	{
		pattern: regexp.MustCompile(`(?i)^\s*ALTER\s+(ROLE|USER|DATABASE)\b`),
		reason:  "ALTER ROLE, ALTER USER and ALTER DATABASE are not permitted on a read-only connection",
	},
	// The remaining entries cover writes that happen outside the transaction's
	// scope, which a read-only transaction does not prevent at all.
	//
	// A DO block executes arbitrary procedural code. Its SQL writes are
	// blocked by the read-only transaction, but an untrusted language such as
	// plperlu or plpython3u reaches the filesystem and the operating system,
	// where the transaction access mode means nothing.
	{
		pattern: regexp.MustCompile(`(?i)^\s*DO\b`),
		reason:  "DO blocks are not permitted on a read-only connection; use a configured custom tool instead",
	},
	// COPY ... TO PROGRAM only reads from the database, so a read-only
	// transaction permits it, whilst it executes a shell command server-side.
	{
		pattern: regexp.MustCompile(`(?i)\bCOPY\b[\s\S]*\bPROGRAM\b`),
		reason:  "COPY ... TO PROGRAM is not permitted on a read-only connection",
	},
	// COPY ... TO a file likewise only reads from the database, whilst it
	// writes a file on the server, the same effect as lo_export. The file
	// name is a string constant, which the residue holds as an empty
	// placeholder in each of the spellings PostgreSQL accepts there: '' for
	// a plain literal, E'' and U&'' for the prefixed forms, and the tag
	// doubled, such as $$$$, for a dollar-quoted one. COPY ... TO STDOUT has
	// no constant after TO, so it is unaffected. A COPY whose query uses
	// SIMILAR TO with a literal pattern is refused as well, a harmless false
	// positive.
	{
		pattern: regexp.MustCompile(`(?i)\bCOPY\b[\s\S]*\bTO\s*(?:(?:E|U&)?''|\$[^$]*\$)`),
		reason:  "COPY ... TO a server file is not permitted on a read-only connection",
	},
	// A Unicode-escaped identifier, U&"\0064blink", is another spelling of
	// the name it decodes to, and an optional UESCAPE clause changes the
	// escape character, so U&"!0064blink" UESCAPE '!' is dblink too. Rather
	// than decode the escapes, which the function name checks below would
	// depend on getting exactly right, every such identifier is refused;
	// ordinary queries have no need of them. In the residue the identifier
	// is the placeholder "" straight after U&, whilst U& "x" with a space is
	// the & operator and a plain quoted identifier. The pattern has no \b
	// before the U, so xU&"a", which PostgreSQL reads as xU & "a", is refused
	// too: a harmless false positive that saves this check from having to
	// agree with the lexer about where an identifier ends.
	{
		pattern: regexp.MustCompile(`(?i)U&""`),
		reason:  "Unicode-escaped identifiers (U&\"...\") are not permitted on a read-only connection",
	},
}

// readOnlySettingRejections lists SET and RESET statements refused on a
// read-only connection. Like readOnlyFunctionRejections they are matched
// against the residue with quoted identifiers exposed, because a setting
// name may be quoted: SET "role" = 'w' changes the role exactly as SET ROLE w
// does, and against the plain residue, where "role" is an empty placeholder,
// it was not recognised. Each pattern is anchored at the start of the
// statement, since SET and RESET can only appear there (multiple statements
// are refused separately), and so that a quoted alias such as "set role"
// elsewhere in a query is not mistaken for one.
//
// Settings that change the role, and settings that change how this guard's
// scanner must read later statements, are refused. The rest of a session's
// settings are left alone; the read-only ones are covered by
// readOnlyGUCPattern.
var readOnlySettingRejections = []readOnlyRejection{
	// Changing the effective role can pick up privileges the configured role
	// does not have, including a role for which writes were never revoked.
	// session_authorization is the parameter behind SET SESSION
	// AUTHORIZATION, and setting it by name has the same effect.
	{
		pattern: regexp.MustCompile(`(?i)^\s*SET\s+(?:SESSION\s+|LOCAL\s+)?(?:ROLE|SESSION_AUTHORIZATION)\b`),
		reason:  "SET ROLE and SET SESSION AUTHORIZATION are not permitted on a read-only connection",
	},
	// sqltext reads a backslash in a plain '...' literal as an ordinary
	// character, which holds only whilst standard_conforming_strings is on,
	// and reads the statement as single-byte-safe text, which holds only
	// for a client encoding such as UTF8 in which no multibyte character
	// contains a backslash byte. With standard_conforming_strings off, or a
	// client encoding such as SJIS, a later statement can hide code inside
	// what the scanner takes for a literal. The pool pins both settings on
	// every connection (internal/database/connection.go); refusing changes
	// to them here stops a request undoing that for the requests after it.
	{
		pattern: regexp.MustCompile(`(?i)^\s*(?:SET|RESET)\s+(?:SESSION\s+|LOCAL\s+)?(?:STANDARD_CONFORMING_STRINGS|CLIENT_ENCODING|NAMES)\b`),
		reason:  "standard_conforming_strings and client_encoding cannot be changed on a read-only connection",
	},
}

// readOnlyFunctionRejections lists functions refused on a read-only
// connection. Each pattern is matched against the residue with quoted
// identifiers exposed (sqltext.StripExposingIdentifiers), because PostgreSQL
// resolves "dblink"(...) and pg_catalog."set_config"(...) to the same
// functions as the unquoted names: matching the plain residue, where every
// quoted identifier is an empty placeholder, let any quoted spelling through
// (GHSA-x7f8-wj9r-jf84). Quoted names are case-sensitive to PostgreSQL but
// are matched without regard to case here, so "DBLINK"(...) is refused too,
// although no such function exists by default.
//
// Each name is refused in two positions. Followed by a parenthesis it is an
// ordinary call, with or without a schema, and with any whitespace or
// comment before the parenthesis. After a dot it may be a call in attribute
// notation: PostgreSQL runs x.f as f(x) when x has no column f, and that
// holds for a text argument as well as a composite one, so
// ('INSERT ...').dblink_exec, or f.dblink_exec where f is the alias of a
// scalar item in FROM, runs dblink_exec with no parenthesis after the name.
// A qualified column or table with one of these names, such as t.ts_stat,
// is refused as a result; an unqualified one is not.
var readOnlyFunctionRejections = []readOnlyRejection{
	// Server-side file writes are outside the transaction's scope.
	{
		pattern: functionNamePattern(`LO_EXPORT|PG_FILE_WRITE|PG_FILE_UNLINK|PG_FILE_RENAME`),
		reason:  "server-side file modification is not permitted on a read-only connection",
	},
	// dblink and postgres_fdw open a fresh session that carries none of this
	// transaction's read-only state, so a write issued through them succeeds
	// unless privileges forbid it.
	//
	// Any call to a function whose name starts with dblink is refused, but
	// after a dot only the names of dblink's functions that take a single
	// argument are, because attribute notation passes exactly one: x.f is
	// f(x). These are every function in dblink 1.2 with one argument and no
	// defaults, as listed by pg_proc on PostgreSQL 18. Matching any name
	// starting with dblink there refused ordinary qualified tables and
	// columns such as public.dblink_audit.
	{
		pattern: regexp.MustCompile(
			`(?i)\bDBLINK\w*\s*\(|\.\s*(?:` + dblinkSingleArgumentFunctions + `)\b`),
		reason: "dblink is not permitted on a read-only connection",
	},
	// These built-ins run SQL passed to them as a string, inside the current
	// transaction, so dblink_exec(...) inside the string reaches dblink
	// without the call appearing as code. Each was confirmed to commit a
	// write through dblink from a read-only transaction against PostgreSQL
	// 18. ts_rewrite is only dangerous in its (tsquery, text) form, but the
	// overloads cannot be told apart by name, so the (tsquery, tsquery,
	// tsquery) form is refused too. query_to_xmlschema is deliberately
	// absent: it only opens a cursor to describe the result, and the same
	// tests found that it never ran a dblink call placed in the select list,
	// in FROM or in a subquery.
	{
		pattern: functionNamePattern(`QUERY_TO_XML|QUERY_TO_XML_AND_XMLSCHEMA|TS_STAT|TS_REWRITE`),
		reason:  "functions that run SQL given as a string (query_to_xml, query_to_xml_and_xmlschema, ts_stat, ts_rewrite) are not permitted on a read-only connection",
	},
	// The tablefunc extension's crosstab functions run the queries passed to
	// them, and connectby builds its query by pasting its table and column
	// name arguments into the SQL unquoted, so either reaches dblink in the
	// same way. Every overload of crosstab, crosstab2, crosstab3, crosstab4
	// and connectby, with connectby injected through its table, key, parent
	// key and order-by arguments, was confirmed to commit a write through
	// dblink from a read-only transaction against PostgreSQL 18.
	{
		pattern: functionNamePattern(`CROSSTAB\d*|CONNECTBY`),
		reason:  "tablefunc functions that run SQL given as a string (crosstab, connectby) are not permitted on a read-only connection",
	},
	// The xml2 extension's xpath_table pastes its relation and criteria
	// arguments into the query it runs, as connectby does, so a subquery
	// given as the relation reaches dblink. This was confirmed to commit a
	// write through dblink from a read-only transaction against PostgreSQL
	// 18.
	{
		pattern: functionNamePattern(`XPATH_TABLE`),
		reason:  "xml2 functions that run SQL given as a string (xpath_table) are not permitted on a read-only connection",
	},
	// set_config() changes a session or transaction setting the same way SET
	// does, but as an ordinary function call rather than a keyword, so its
	// arguments can be built at runtime instead of written as literal text:
	// SELECT set_config(chr(100)||chr(101)||..., 'off', false) sets
	// default_transaction_read_only just as effectively as a literal SET, and
	// the setting name never appears anywhere in the statement text for
	// readOnlyGUCPattern to match. No fixed pattern can distinguish that from
	// a harmless call, so every call is refused outright, the same blanket
	// treatment DO blocks get, rather than trying to recognise which calls
	// are dangerous.
	{
		pattern: functionNamePattern(`SET_CONFIG`),
		reason:  "set_config() is not permitted on a read-only connection",
	},
}

// dblinkSingleArgumentFunctions is an alternation of the dblink functions
// that can be called in attribute notation. See readOnlyFunctionRejections.
const dblinkSingleArgumentFunctions = `DBLINK|DBLINK_EXEC|DBLINK_CONNECT|DBLINK_CONNECT_U|` +
	`DBLINK_DISCONNECT|DBLINK_CLOSE|DBLINK_CANCEL_QUERY|DBLINK_ERROR_MESSAGE|` +
	`DBLINK_GET_NOTIFY|DBLINK_GET_PKEY|DBLINK_GET_RESULT|DBLINK_IS_BUSY`

// functionNamePattern returns a pattern matching any of the given function
// names, an alternation of regular expressions, where it is followed by a
// parenthesis or follows a dot. See readOnlyFunctionRejections.
func functionNamePattern(names string) *regexp.Regexp {
	return regexp.MustCompile(
		`(?i)\b(?:` + names + `)\s*\(|\.\s*(?:` + names + `)\b`)
}

// readOnlyGUCPattern matches the settings that control read-only behaviour.
// This is checked against the comment-stripped statement with literals left
// intact, because the usual way of reaching these settings is through a
// string literal: set_config('default_transaction_read_only', 'off', true).
var readOnlyGUCPattern = regexp.MustCompile(`(?i)\b(DEFAULT_)?TRANSACTION_READ_ONLY\b`)

// settingChangePattern matches the constructs capable of changing a setting.
// Requiring one of these alongside a read-only setting name means an ordinary
// query that merely mentions the name, such as a lookup in a configuration
// table, is not rejected.
//
// The set_config name is matched on its own, without requiring a
// parenthesis after it. bare keeps quoted identifiers, and comments inside
// literals, as written, so a parenthesis requirement missed
// "set_config"(...) and set_config/**/(...). Every set_config call outside a
// literal is refused by readOnlyFunctionRejections before this check runs,
// so what this catches is a call inside a literal that is run as SQL.
var settingChangePattern = regexp.MustCompile(`(?i)(\bSET\b|\bRESET\b|\bSET_CONFIG\b)`)

// validateReadOnlyQuery checks whether a statement attempts to escape
// read-only mode, and returns an error describing the first problem found.
// It is called only when the connection does not allow writes.
//
// The check errs towards rejection: where the text cannot be scanned
// unambiguously the scanner leaves the doubtful section in place to be matched
// as code, so malformed input is more likely to be refused than admitted.
func validateReadOnlyQuery(query string) error {
	residue, bare := stripSQLNoise(query)

	if hasMultipleStatements(residue) {
		return fmt.Errorf(
			"query rejected: multiple SQL statements in a single request " +
				"are not permitted on a read-only connection")
	}

	for _, rejection := range readOnlyRejections {
		if rejection.pattern.MatchString(residue) {
			return fmt.Errorf("query rejected: %s", rejection.reason)
		}
	}

	names := sqltext.StripExposingIdentifiers(query)
	for _, rejections := range [][]readOnlyRejection{readOnlySettingRejections, readOnlyFunctionRejections} {
		for _, rejection := range rejections {
			if rejection.pattern.MatchString(names) {
				return fmt.Errorf("query rejected: %s", rejection.reason)
			}
		}
	}

	// The setting name is looked for with literals intact, so that a name
	// passed to set_config() is still found, including from inside a DO block.
	if readOnlyGUCPattern.MatchString(bare) && settingChangePattern.MatchString(bare) {
		return fmt.Errorf(
			"query rejected: queries cannot change " +
				"'transaction_read_only' or 'default_transaction_read_only' " +
				"when the database connection is in read-only mode")
	}

	return nil
}

// hasMultipleStatements reports whether the residue holds more than one
// statement. Trailing separators are ignored so that a single statement
// written with a terminating semicolon is accepted.
func hasMultipleStatements(residue string) bool {
	return sqltext.HasMultipleStatements(residue)
}

// stripSQLNoise scans a statement into the two normalised forms the checks in
// this package match against. The scanner itself lives in internal/sqltext,
// which internal/chat also uses so that the write-confirmation prompt reasons
// about a statement the same way this guard does.
func stripSQLNoise(query string) (residue string, bare string) {
	return sqltext.Strip(query)
}
