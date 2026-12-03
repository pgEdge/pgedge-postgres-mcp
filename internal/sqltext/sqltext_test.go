/*-------------------------------------------------------------------------
 *
 * pgEdge Natural Language Agent
 *
 * Copyright (c) 2025 - 2026, pgEdge, Inc.
 * This software is released under The PostgreSQL License
 *
 *-------------------------------------------------------------------------
 */

package sqltext

import "testing"

func TestStrip(t *testing.T) {
	tests := []struct {
		name        string
		query       string
		wantResidue string
		wantBare    string
	}{
		{
			name:        "dollar quote with a non-ASCII tag is blanked",
			query:       "SELECT $é$it's$é$, f()",
			wantResidue: "SELECT $é$$é$, f()",
			wantBare:    "SELECT $é$it's$é$, f()",
		},
		{
			name:        "non-ASCII byte before $ continues an identifier",
			query:       "SELECT 1 AS é$a$, 'x' $a$",
			wantResidue: "SELECT 1 AS é$a$, '' $a$",
			wantBare:    "SELECT 1 AS é$a$, 'x' $a$",
		},
		{
			name:        "non-ASCII byte before E continues an identifier",
			query:       `SELECT éE'\', f()`,
			wantResidue: "SELECT éE'', f()",
			wantBare:    `SELECT éE'\', f()`,
		},
		{
			name:        "plain statement is unchanged",
			query:       "SELECT 1",
			wantResidue: "SELECT 1",
			wantBare:    "SELECT 1",
		},
		{
			name:        "string literal is blanked in the residue only",
			query:       "SELECT 'DELETE'",
			wantResidue: "SELECT ''",
			wantBare:    "SELECT 'DELETE'",
		},
		{
			name:        "quoted identifier is blanked in the residue only",
			query:       `SELECT "delete" FROM t`,
			wantResidue: `SELECT "" FROM t`,
			wantBare:    `SELECT "delete" FROM t`,
		},
		{
			name:        "doubled quote does not end a literal early",
			query:       "SELECT 'it''s DELETE'",
			wantResidue: "SELECT ''",
			wantBare:    "SELECT 'it''s DELETE'",
		},
		{
			name:        "line comment becomes a separator",
			query:       "SELECT 1 -- DROP TABLE t\n",
			wantResidue: "SELECT 1  \n",
			wantBare:    "SELECT 1  \n",
		},
		{
			// scan.l ends a "--" comment at \r as well as \n, so the code
			// after a lone carriage return is code, not part of the comment.
			name:        "carriage return ends a line comment",
			query:       "1=1 --\r AND f()",
			wantResidue: "1=1  \r AND f()",
			wantBare:    "1=1  \r AND f()",
		},
		{
			name:        "vertical tab becomes a space",
			query:       "READ\vWRITE 'a\vb'",
			wantResidue: "READ WRITE ''",
			wantBare:    "READ WRITE 'a\vb'",
		},
		{
			name:        "block comment becomes a separator",
			query:       "SEL/* hidden */ECT 1",
			wantResidue: "SEL ECT 1",
			wantBare:    "SEL ECT 1",
		},
		{
			name:        "nested block comment is consumed whole",
			query:       "SELECT /* a /* b */ c */ 1",
			wantResidue: "SELECT   1",
			wantBare:    "SELECT   1",
		},
		{
			name:        "dollar quoted body is blanked in the residue only",
			query:       "DO $tag$ DROP TABLE t $tag$",
			wantResidue: "DO $tag$$tag$",
			wantBare:    "DO $tag$ DROP TABLE t $tag$",
		},
		{
			name:        "positional parameter is not a dollar quote",
			query:       "SELECT * FROM t WHERE id = $1",
			wantResidue: "SELECT * FROM t WHERE id = $1",
			wantBare:    "SELECT * FROM t WHERE id = $1",
		},
		{
			// Read as a doubled quote the literal would run to the end of the
			// statement and hide the INTO, which is a write going unseen.
			name:        "escape string backslash-quote does not close the literal",
			query:       `SELECT E'\'' INTO backup FROM users`,
			wantResidue: `SELECT E'' INTO backup FROM users`,
			wantBare:    `SELECT E'\'' INTO backup FROM users`,
		},
		{
			name:        "escape string with a trailing backslash escape",
			query:       `SELECT E'a\'' , x INTO t FROM u`,
			wantResidue: `SELECT E'' , x INTO t FROM u`,
			wantBare:    `SELECT E'a\'' , x INTO t FROM u`,
		},
		{
			name:        "lowercase e prefix is also an escape string",
			query:       `SELECT e'\'' INTO t`,
			wantResidue: `SELECT e'' INTO t`,
			wantBare:    `SELECT e'\'' INTO t`,
		},
		{
			name:        "escaped backslash does not escape the closing quote",
			query:       `SELECT E'a\\' INTO t`,
			wantResidue: `SELECT E'' INTO t`,
			wantBare:    `SELECT E'a\\' INTO t`,
		},
		{
			// standard_conforming_strings is on by default, so this backslash
			// is an ordinary character and the literal ends at the next quote.
			name:        "plain literal does not honour a backslash escape",
			query:       `SELECT 'a\' , x INTO t FROM u`,
			wantResidue: `SELECT '' , x INTO t FROM u`,
			wantBare:    `SELECT 'a\' , x INTO t FROM u`,
		},
		{
			name:        "an E ending an identifier is not an escape prefix",
			query:       `SELECT * FROM table_e'a\' , x`,
			wantResidue: `SELECT * FROM table_e'' , x`,
			wantBare:    `SELECT * FROM table_e'a\' , x`,
		},
		{
			name:        "unterminated literal consumes the remainder",
			query:       "SELECT 'oops",
			wantResidue: "SELECT ''",
			wantBare:    "SELECT 'oops",
		},
		{
			name:        "unclosed dollar quote falls through as code",
			query:       "SELECT $tag$ DROP TABLE t",
			wantResidue: "SELECT $tag$ DROP TABLE t",
			wantBare:    "SELECT $tag$ DROP TABLE t",
		},
		{
			// A $ that continues an identifier is not a delimiter: PostgreSQL
			// treats x$tag$ as one identifier. Reading it as one anyway
			// mistook the second $ for the tag's own closing mark, forming a
			// bogus tag "$tag$" whose next occurrence, planted in the
			// trailing comment, closed a body that swallowed the DELETE.
			name:        "dollar sign continuing an identifier does not start a tag",
			query:       "SELECT 1 AS x$tag$; DELETE FROM t -- $tag$",
			wantResidue: "SELECT 1 AS x$tag$; DELETE FROM t  ",
			wantBare:    "SELECT 1 AS x$tag$; DELETE FROM t  ",
		},
		{
			name:        "dollar quote immediately after an identifier without a tag",
			query:       "SELECT 1 AS x$$; DELETE FROM t -- $$",
			wantResidue: "SELECT 1 AS x$$; DELETE FROM t  ",
			wantBare:    "SELECT 1 AS x$$; DELETE FROM t  ",
		},
		{
			// The same decoy hiding a single statement's own INTO, rather
			// than a smuggled second statement, is the more severe case: a
			// SELECT INTO genuinely writes, and unlike a smuggled statement
			// it is not stopped by the one-statement-per-message extended
			// query protocol, since it really is only one statement.
			name:        "dollar sign continuing an identifier does not hide a SELECT INTO",
			query:       "SELECT 1 AS x$tag$ INTO backup FROM users -- $tag$",
			wantResidue: "SELECT 1 AS x$tag$ INTO backup FROM users  ",
			wantBare:    "SELECT 1 AS x$tag$ INTO backup FROM users  ",
		},
		{
			name:        "dollar quote after a space still opens normally",
			query:       "DO $ $tag$ DROP TABLE t $tag$",
			wantResidue: "DO $ $tag$$tag$",
			wantBare:    "DO $ $tag$ DROP TABLE t $tag$",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			residue, bare := Strip(tt.query)
			if residue != tt.wantResidue {
				t.Errorf("Strip(%q) residue = %q, want %q",
					tt.query, residue, tt.wantResidue)
			}
			if bare != tt.wantBare {
				t.Errorf("Strip(%q) bare = %q, want %q",
					tt.query, bare, tt.wantBare)
			}
		})
	}
}

func TestStripExposingIdentifiers(t *testing.T) {
	tests := []struct {
		name  string
		query string
		want  string
	}{
		{
			name:  "quoted identifier is replaced by its name",
			query: `SELECT "set_config"('a', 'b', false)`,
			want:  `SELECT  set_config ('', '', false)`,
		},
		{
			name:  "schema-qualified quoted name",
			query: `SELECT pg_catalog."set_config"(x)`,
			want:  `SELECT pg_catalog. set_config (x)`,
		},
		{
			name:  "punctuation and doubled quotes become spaces",
			query: `SELECT "a""b(c" FROM t`,
			want:  `SELECT  a  b c  FROM t`,
		},
		{
			name:  "name cannot run into the identifier before it",
			query: `SELECT x"dblink"(1)`,
			want:  `SELECT x dblink (1)`,
		},
		{
			name:  "literals, comments and dollar quotes are still blanked",
			query: `SELECT '"dblink"(' /* "dblink"( */, $$"dblink"($$`,
			want:  `SELECT ''  , $$$$`,
		},
		{
			name:  "Unicode-escaped identifier is not decoded",
			query: `SELECT U&"\0064blink"(1)`,
			want:  `SELECT U&  0064blink (1)`,
		},
		{
			name:  "unterminated quoted identifier exposes the remainder",
			query: `SELECT "dblink(`,
			want:  `SELECT  dblink `,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := StripExposingIdentifiers(tt.query); got != tt.want {
				t.Errorf("StripExposingIdentifiers(%q) = %q, want %q",
					tt.query, got, tt.want)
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
		{"SELECT 1;  \n", false},
		{"SELECT 1;\f\v\r\t", false},
		{"SELECT 1; SELECT 2", true},
		{"SELECT 1; COMMIT; SET x = 1", true},
		{"", false},
	}

	for _, tt := range tests {
		t.Run(tt.residue, func(t *testing.T) {
			if got := HasMultipleStatements(tt.residue); got != tt.want {
				t.Errorf("HasMultipleStatements(%q) = %v, want %v",
					tt.residue, got, tt.want)
			}
		})
	}
}

func TestIsSpace(t *testing.T) {
	// The space class in PostgreSQL's scan.l: [ \t\n\r\f\v].
	for c := 0; c < 256; c++ {
		want := c == ' ' || c == '\t' || c == '\n' || c == '\r' ||
			c == '\f' || c == '\v'
		if got := IsSpace(byte(c)); got != want {
			t.Errorf("IsSpace(%#x) = %v, want %v", c, got, want)
		}
	}
}

// TestTrimTrailingNoise verifies that trailing semicolons, whitespace and
// comments are stripped before LIMIT/OFFSET are appended, preventing syntax
// errors like "SELECT 1; LIMIT 101" (GitHub issue #110) and keeping
// "SELECT 1; -- x" a single statement once a clause is appended on a new
// line (GHSA-g9qg-3xh4-q98g).
func TestTrimTrailingNoise(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{
			name:     "no semicolon",
			input:    "SELECT 1",
			expected: "SELECT 1",
		},
		{
			name:     "single trailing semicolon",
			input:    "SELECT 1;",
			expected: "SELECT 1",
		},
		{
			name:     "semicolon with trailing space",
			input:    "SELECT 1; ",
			expected: "SELECT 1",
		},
		{
			name:     "multiple trailing semicolons",
			input:    "SELECT 1;;;",
			expected: "SELECT 1",
		},
		{
			name:     "leading and trailing whitespace",
			input:    "  SELECT 1;  ",
			expected: "  SELECT 1",
		},
		{
			name:     "interleaved trailing semicolons and spaces",
			input:    "SELECT 1; ;",
			expected: "SELECT 1",
		},
		{
			name:     "semicolons and spaces only",
			input:    " ; ;;  ",
			expected: "",
		},
		{
			name:     "empty string",
			input:    "",
			expected: "",
		},
		{
			name:     "whitespace only",
			input:    "   ",
			expected: "",
		},
		{
			name:     "trailing semicolon after string literal",
			input:    "SELECT '1;2';",
			expected: "SELECT '1;2'",
		},
		{
			name:     "tabs and newlines",
			input:    "SELECT 1;\n\t",
			expected: "SELECT 1",
		},
		{
			name:     "semicolon in middle preserved",
			input:    "SELECT '1;2'",
			expected: "SELECT '1;2'",
		},
		{
			name:     "trailing line comment",
			input:    "SELECT * FROM t -- x",
			expected: "SELECT * FROM t",
		},
		{
			name:     "semicolon before trailing line comment",
			input:    "SELECT * FROM t; -- x",
			expected: "SELECT * FROM t",
		},
		{
			name:     "line comment ended by carriage return",
			input:    "SELECT 1 -- x\r;\r-- y",
			expected: "SELECT 1",
		},
		{
			name:     "closed block comments and semicolons interleaved",
			input:    "SELECT 1 /* a */; /* b /* nested */ c */ ;\n",
			expected: "SELECT 1",
		},
		{
			name:     "comment in the middle preserved",
			input:    "SELECT 1 -- x\n+ 2;",
			expected: "SELECT 1 -- x\n+ 2",
		},
		{
			name:     "comment only",
			input:    "-- nothing here",
			expected: "",
		},
		{
			name:     "comment marker inside a literal preserved",
			input:    "SELECT '-- x'",
			expected: "SELECT '-- x'",
		},
		{
			name:     "comment marker inside a quoted identifier preserved",
			input:    `SELECT 1 AS "/* x */"; -- y`,
			expected: `SELECT 1 AS "/* x */"`,
		},
		{
			name:     "comment marker inside a dollar quote preserved",
			input:    "SELECT $$ -- x $$;",
			expected: "SELECT $$ -- x $$",
		},
		{
			name:     "comment marker inside an escape string preserved",
			input:    `SELECT E'\' -- x'`,
			expected: `SELECT E'\' -- x'`,
		},
		{
			name:     "unterminated block comment kept for the server to reject",
			input:    "SELECT 1 /* x",
			expected: "SELECT 1 /* x",
		},
		{
			name:     "unterminated nested block comment kept",
			input:    "SELECT 1 /* /* x */",
			expected: "SELECT 1 /* /* x */",
		},
		{
			name:     "unterminated literal kept",
			input:    "SELECT 'x -- y",
			expected: "SELECT 'x -- y",
		},
		{
			name:     "unterminated dollar quote is ordinary text",
			input:    "SELECT $$x -- y",
			expected: "SELECT $$x",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := TrimTrailingNoise(tt.input)
			if result != tt.expected {
				t.Errorf("got %q, want %q", result, tt.expected)
			}
		})
	}
}
