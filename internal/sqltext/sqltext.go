/*-------------------------------------------------------------------------
 *
 * pgEdge Natural Language Agent
 *
 * Copyright (c) 2025 - 2026, pgEdge, Inc.
 * This software is released under The PostgreSQL License
 *
 *-------------------------------------------------------------------------
 */

// Package sqltext provides the textual scanning shared by the checks that
// need to reason about a SQL statement without parsing it.
//
// Two callers rely on it, for different purposes. The read-only guardrails in
// internal/tools use it to decide whether a statement may run at all, and the
// write classifier in internal/chat uses it to decide whether the user should
// be asked to confirm a statement before it runs. Both need the same thing:
// the statement's code with its comments and literals taken out of the way, so
// that a keyword inside a string cannot be mistaken for the real thing, and a
// comment cannot be used to hide one.
//
// The scanner is deliberately conservative rather than complete. It does not
// parse SQL, and it is not a substitute for the transaction access mode that
// actually enforces read-only behaviour at the server.
package sqltext

import "strings"

// Strip scans a statement once and returns two normalised forms.
//
// residue has comments removed and every string literal, dollar-quoted block
// and quoted identifier replaced by an empty placeholder, leaving only what
// PostgreSQL would treat as code. bare has comments removed but literals left
// intact, for the checks that must see inside a literal.
//
// The scanner is deliberately conservative rather than complete. Where a
// construct is ambiguous or unterminated it stops treating the text as a
// literal and lets the remainder fall through to the residue as code, so the
// failure mode is a rejected valid query rather than an admitted hostile one.
// Backslash escapes are honoured inside an E'...' escape string constant and
// nowhere else. In a plain '...' literal a backslash is an ordinary character
// under standard_conforming_strings, which is the default, so treating it as
// an escape there would run the literal past its real end and hide the code
// that follows.
//
// A vertical tab outside a literal is written to both forms as a space.
// PostgreSQL's lexer treats it as whitespace (see IsSpace), but Go's regexp
// \s does not match it, so left in place it would let "READ\vWRITE" slip
// past a pattern written as READ\s+WRITE.
func Strip(query string) (residue string, bare string) {
	return scan(query, false)
}

// StripExposingIdentifiers returns the residue that Strip does, except that
// each double-quoted identifier is replaced by its name rather than by an
// empty placeholder. Every byte of the identifier other than an ASCII letter,
// digit or underscore, the enclosing quotes included, is written as a space,
// so "set_config" becomes " set_config " and a name can neither run into the
// tokens either side of it nor carry punctuation into the checks.
//
// PostgreSQL resolves "set_config"(...) to set_config(), so a check for a
// function name that matched only the residue would miss every quoted
// spelling of it. This form is for checks of that kind. It is not a
// replacement for the residue in checks that look for keywords or clauses:
// there a quoted identifier is a name and not a keyword, and exposing it
// would make a column aliased "limit" look like a LIMIT clause.
//
// A Unicode-escaped identifier, U&"...", is exposed undecoded, so its name
// is not reliably visible here; callers that need to see it must refuse
// such identifiers separately.
func StripExposingIdentifiers(query string) string {
	residue, _ := scan(query, true)
	return residue
}

// scan implements Strip and StripExposingIdentifiers. When
// exposeIdentifiers is set, quoted identifiers are written to the residue
// as described for StripExposingIdentifiers.
func scan(query string, exposeIdentifiers bool) (residue string, bare string) {
	var res, bar strings.Builder
	res.Grow(len(query))
	bar.Grow(len(query))

	i := 0
	for i < len(query) {
		switch {
		case isLineCommentStart(query, i):
			i = skipLineCommentBody(query, i)
			writeNoiseSeparator(&res, &bar)

		case isBlockCommentStart(query, i):
			i = skipBlockComment(query, i)
			writeNoiseSeparator(&res, &bar)

		case escapeStringStart(query, i):
			// Write the E through to both forms, then consume the literal
			// itself with backslash escapes honoured.
			res.WriteByte(query[i])
			bar.WriteByte(query[i])
			i = consumeQuoted(query, i+1, '\'', true, &res, &bar)

		case query[i] == '\'':
			i = consumeQuoted(query, i, '\'', false, &res, &bar)

		case query[i] == '"' && exposeIdentifiers:
			end := endOfQuoted(query, i, '"', false)
			bar.WriteString(query[i:end])
			writeIdentifierName(&res, query[i:end])
			i = end

		case query[i] == '"':
			i = consumeQuoted(query, i, '"', false, &res, &bar)

		case query[i] == '$':
			if dollarQuoteCanStartAt(query, i) {
				if end, ok := consumeDollarQuote(query, i, &res, &bar); ok {
					i = end
					continue
				}
			}
			// Not a dollar quote, never closed, or continuing an
			// identifier: treat as ordinary text so that anything
			// following is still scanned as code.
			res.WriteByte(query[i])
			bar.WriteByte(query[i])
			i++

		case query[i] == '\v':
			res.WriteByte(' ')
			bar.WriteByte(' ')
			i++

		default:
			res.WriteByte(query[i])
			bar.WriteByte(query[i])
			i++
		}
	}

	return res.String(), bar.String()
}

// TrimTrailingNoise removes everything after the statement's last token of
// code: trailing whitespace, semicolons, line comments and closed block
// comments, in any order and any number. Literals, quoted identifiers and
// dollar-quoted blocks count as code, so a semicolon or comment marker inside
// one is never mistaken for trailing noise.
//
// Callers that append a clause to a caller-supplied statement use this so
// that "SELECT ...; -- note" still forms a single statement once the clause
// is added. An unterminated block comment, literal or dollar quote is left in
// place rather than trimmed, so that PostgreSQL still rejects the statement
// as it would have done without the clause.
func TrimTrailingNoise(query string) string {
	codeEnd := 0
	i := 0
	for i < len(query) {
		switch {
		case isLineCommentStart(query, i):
			i = skipLineCommentBody(query, i)

		case isBlockCommentStart(query, i):
			end, closed := endOfBlockComment(query, i)
			if !closed {
				codeEnd = end
			}
			i = end

		case escapeStringStart(query, i):
			i = endOfQuoted(query, i+1, '\'', true)
			codeEnd = i

		case query[i] == '\'' || query[i] == '"':
			i = endOfQuoted(query, i, query[i], false)
			codeEnd = i

		case query[i] == '$' && dollarQuoteCanStartAt(query, i):
			end := 0
			if tag, ok := dollarQuoteTag(query, i); ok {
				end = endOfDollarQuote(query, i, tag)
			}
			if end <= 0 {
				// Not a closed dollar quote: an ordinary byte, as in Strip.
				end = i + 1
			}
			i = end
			codeEnd = i

		case query[i] == ';' || IsSpace(query[i]):
			i++

		default:
			i++
			codeEnd = i
		}
	}
	return query[:codeEnd]
}

// HasMultipleStatements reports whether the residue holds more than one
// statement. Trailing separators are ignored so that a single statement
// written with a terminating semicolon is accepted.
func HasMultipleStatements(residue string) bool {
	return strings.Contains(strings.TrimRight(residue, ";"+spaceChars), ";")
}

// spaceChars holds the bytes PostgreSQL's lexer treats as whitespace: the
// space class in src/backend/parser/scan.l, [ \t\n\r\f\v]. Vertical tab
// joined that class in PostgreSQL 17. It is counted here for every server
// version, because the checks built on this package are safer splitting a
// token in two than reading two tokens as one: "table_to_xml\v(" must still
// be seen as a name followed by a parenthesis.
const spaceChars = " \t\n\r\f\v"

// IsSpace reports whether c is whitespace to PostgreSQL's lexer. Code that
// splits a statement into tokens must use this rather than its own list, so
// that the scanners cannot drift apart from each other or from the server.
func IsSpace(c byte) bool {
	return strings.IndexByte(spaceChars, c) >= 0
}

// writeNoiseSeparator writes a single space to both builders, in place of a
// dropped comment, so that the comment cannot join the tokens on either
// side of it.
func writeNoiseSeparator(res, bar *strings.Builder) {
	res.WriteByte(' ')
	bar.WriteByte(' ')
}

// skipLineCommentBody returns the index just past a "--" line comment
// starting at i: the position of the next newline, or the end of the
// string if the comment runs to the end of it. As in scan.l, where a
// comment is "--" followed by any run of bytes other than \n and \r, a
// carriage return ends the comment as well as a line feed. Ending it only
// at \n would hide everything after a lone \r from the checks, whilst the
// server runs it as code.
func skipLineCommentBody(query string, i int) int {
	if end := strings.IndexAny(query[i:], "\n\r"); end >= 0 {
		return i + end
	}
	return len(query)
}

// consumeQuoted returns the index just past a quoted literal or identifier
// starting at i, having written the original text to bar and an empty
// same-quote placeholder to res.
func consumeQuoted(query string, i int, quote byte, escapes bool, res, bar *strings.Builder) int {
	end := endOfQuoted(query, i, quote, escapes)
	bar.WriteString(query[i:end])
	res.WriteByte(quote)
	res.WriteByte(quote)
	return end
}

// writeIdentifierName writes a quoted identifier, quotes included, to res
// with every byte other than an ASCII letter, digit or underscore replaced
// by a space. A doubled quote inside the name therefore becomes two spaces,
// which cannot join the parts either side of it into a different name.
func writeIdentifierName(res *strings.Builder, quoted string) {
	for j := 0; j < len(quoted); j++ {
		c := quoted[j]
		if c == '_' || isASCIILetter(c) || isASCIIDigit(c) {
			res.WriteByte(c)
		} else {
			res.WriteByte(' ')
		}
	}
}

// consumeDollarQuote reports whether a dollar-quoted block starts at i, and
// if so returns the index just past it, having written the original text to
// bar and the tag doubled to res. Reports false if there is no valid, closed
// dollar-quote at i, in which case the caller falls back to treating
// query[i] as ordinary text.
func consumeDollarQuote(query string, i int, res, bar *strings.Builder) (int, bool) {
	tag, ok := dollarQuoteTag(query, i)
	if !ok {
		return 0, false
	}
	end := endOfDollarQuote(query, i, tag)
	if end <= 0 {
		return 0, false
	}
	bar.WriteString(query[i:end])
	res.WriteString(tag)
	res.WriteString(tag)
	return end, true
}

func isLineCommentStart(query string, i int) bool {
	return query[i] == '-' && i+1 < len(query) && query[i+1] == '-'
}

func isBlockCommentStart(query string, i int) bool {
	return query[i] == '/' && i+1 < len(query) && query[i+1] == '*'
}

// skipBlockComment returns the index just past a block comment, honouring the
// nesting that PostgreSQL allows. An unterminated comment consumes the rest of
// the statement, which is what the server would do with it too.
func skipBlockComment(query string, i int) int {
	end, _ := endOfBlockComment(query, i)
	return end
}

// endOfBlockComment returns the index just past a block comment starting at
// i, and whether the comment was closed. An unterminated comment runs to the
// end of the string; PostgreSQL rejects such a statement outright with
// "unterminated /* comment".
func endOfBlockComment(query string, i int) (int, bool) {
	depth := 0
	for i < len(query) {
		if isBlockCommentStart(query, i) {
			depth++
			i += 2
			continue
		}
		if query[i] == '*' && i+1 < len(query) && query[i+1] == '/' {
			depth--
			i += 2
			if depth == 0 {
				return i, true
			}
			continue
		}
		i++
	}
	return len(query), false
}

// endOfQuoted returns the index just past a literal or quoted identifier that
// starts at i, treating a doubled quote character as an escaped one. An
// unterminated quote consumes the remainder of the statement.
//
// When escapes is set the literal is an escape string constant, E'...', in
// which a backslash escapes the character after it. Honouring that matters:
// in E'\” the backslash escapes the first quote and the second closes the
// literal, whereas reading the pair as a doubled quote runs the literal on to
// the end of the statement and hides whatever follows it.
func endOfQuoted(query string, i int, quote byte, escapes bool) int {
	i++
	for i < len(query) {
		if escapes && query[i] == '\\' && i+1 < len(query) {
			i += 2
			continue
		}
		if query[i] != quote {
			i++
			continue
		}
		if i+1 < len(query) && query[i+1] == quote {
			i += 2
			continue
		}
		return i + 1
	}
	return len(query)
}

// escapeStringStart reports whether an E'...' escape string constant starts at
// i, that is whether query[i] is an E introducing a literal rather than an
// ordinary identifier character. Backslash escapes are honoured only for these
// literals: with standard_conforming_strings on, which is the default, a
// backslash in a plain '...' literal is an ordinary character, and treating it
// as an escape there would run that literal past its real end.
func escapeStringStart(query string, i int) bool {
	if query[i] != 'E' && query[i] != 'e' {
		return false
	}
	if i+1 >= len(query) || query[i+1] != '\'' {
		return false
	}
	// An E that continues an identifier, as in "table_e'x'", is not a prefix.
	return i == 0 || !isIdentifierByte(query[i-1])
}

// isIdentifierByte reports whether c can continue an unquoted identifier.
// PostgreSQL's lexer treats every byte from 0x80 to 0xFF as an identifier
// letter (ident_start and ident_cont in scan.l), so a non-ASCII byte must
// count here too: otherwise "éE'...'" or "é$a$" would be read as starting an
// escape string or a dollar quote when PostgreSQL sees one identifier.
func isIdentifierByte(c byte) bool {
	return c == '_' || c >= 0x80 || isASCIILetter(c) || isASCIIDigit(c)
}

// dollarQuoteCanStartAt reports whether a dollar-quote tag may begin at i.
// PostgreSQL treats $ as a legal, non-initial identifier character, so
// "x$tag$" lexes as the single identifier x$tag$, not as x followed by a
// dollar-quote delimiter. Without this check, dollarQuoteTag reads forward
// from that first $ and accepts the second one as the tag's own closing
// mark, mistaking two bytes of an identifier for a two-character tag
// "$tag$". Once that bogus tag is accepted, the scanner searches for its
// next literal occurrence to close the body, and an attacker who plants one
// later in the statement, for example inside a trailing comment, can make
// everything in between disappear from the residue, including a smuggled
// statement.
func dollarQuoteCanStartAt(query string, i int) bool {
	return i == 0 || (!isIdentifierByte(query[i-1]) && query[i-1] != '$')
}

// dollarQuoteTag returns the opening tag of a dollar-quoted string starting at
// i, for example "$$" or "$body$". It reports false for anything else,
// including positional parameter references such as $1, whose digit start is
// not a valid tag. As in PostgreSQL's lexer (dolq_start and dolq_cont in
// scan.l), a tag may contain any byte from 0x80 to 0xFF. Missing that once
// let "$é$'$é$" desynchronise this scanner from the server: PostgreSQL saw a
// dollar-quoted string, while this scanner saw a quote opening a literal that
// hid the code after it (GHSA-v7qq-mq6v-4f63).
func dollarQuoteTag(query string, i int) (string, bool) {
	j := i + 1
	for j < len(query) {
		c := query[j]
		switch {
		case c == '$':
			return query[i : j+1], true
		case c == '_' || c >= 0x80 || isASCIILetter(c):
			j++
		case isASCIIDigit(c) && j > i+1:
			// Digits are allowed in a tag, just not as its first character.
			j++
		default:
			return "", false
		}
	}
	return "", false
}

// endOfDollarQuote returns the index just past the closing tag of a
// dollar-quoted string, or 0 if the string is never closed.
func endOfDollarQuote(query string, i int, tag string) int {
	body := query[i+len(tag):]
	end := strings.Index(body, tag)
	if end < 0 {
		return 0
	}
	return i + len(tag) + end + len(tag)
}

func isASCIILetter(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

func isASCIIDigit(c byte) bool {
	return c >= '0' && c <= '9'
}
