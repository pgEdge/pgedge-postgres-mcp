/*-------------------------------------------------------------------------
 *
 * pgEdge Natural Language Agent
 *
 * Copyright (c) 2025 - 2026, pgEdge, Inc.
 * This software is released under The PostgreSQL License
 *
 *-------------------------------------------------------------------------
 */

package tsv

import (
	"encoding/json"
	"fmt"
	"math/big"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
)

// NullValue is how a SQL NULL is written in TSV output. It follows the
// text format of PostgreSQL's COPY command, so that a NULL cannot be
// mistaken for an empty string; a literal backslash in a value is written
// as two backslashes, so a value can never read as NullValue either.
const NullValue = `\N`

// FormatValue converts a value to a TSV-safe string.
// Handles NULLs, special characters, and complex types. A time.Time is
// written as a timestamp with time zone, since without the column's type
// there is no telling whether it came from a date, timestamp or
// timestamptz column; use FormatColumnValue when the type is known.
func FormatValue(v interface{}) string {
	return FormatColumnValue(v, 0)
}

// FormatColumnValue converts a value read from a column with the given
// PostgreSQL type OID to a TSV-safe string. The type decides how a
// time.Time is written, since pgx decodes date, timestamp and timestamptz
// values alike to time.Time; pass 0 when the type is not known.
func FormatColumnValue(v interface{}, typeOID uint32) string {
	if v == nil {
		return NullValue
	}

	var s string
	switch val := v.(type) {
	case string:
		s = val
	case []byte:
		s = string(val)
	case time.Time:
		switch typeOID {
		case pgtype.DateOID:
			s = formatDate(val)
		case pgtype.TimestampOID:
			s = formatTimestamp(val, false)
		default:
			s = formatTimestamp(val, true)
		}
	case pgtype.InfinityModifier:
		// pgx returns this for an infinite date or timestamp
		s = val.String()
	case bool:
		if val {
			s = "true"
		} else {
			s = "false"
		}
	case int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64:
		s = fmt.Sprintf("%d", val)
	case float32, float64:
		s = fmt.Sprintf("%v", val)

	// PostgreSQL pgtype types from pgx driver
	case pgtype.Numeric:
		if !val.Valid {
			return NullValue
		}
		if val.NaN {
			return "NaN"
		}
		if val.InfinityModifier == pgtype.Infinity {
			return "Infinity"
		}
		if val.InfinityModifier == pgtype.NegativeInfinity {
			return "-Infinity"
		}
		// Convert to string representation: Int * 10^Exp
		s = formatNumeric(val.Int, val.Exp)

	case pgtype.Float8:
		if !val.Valid {
			return NullValue
		}
		s = fmt.Sprintf("%v", val.Float64)

	case pgtype.Float4:
		if !val.Valid {
			return NullValue
		}
		s = fmt.Sprintf("%v", val.Float32)

	case pgtype.Int8:
		if !val.Valid {
			return NullValue
		}
		s = fmt.Sprintf("%d", val.Int64)

	case pgtype.Int4:
		if !val.Valid {
			return NullValue
		}
		s = fmt.Sprintf("%d", val.Int32)

	case pgtype.Int2:
		if !val.Valid {
			return NullValue
		}
		s = fmt.Sprintf("%d", val.Int16)

	case pgtype.Text:
		if !val.Valid {
			return NullValue
		}
		s = val.String

	case pgtype.Bool:
		if !val.Valid {
			return NullValue
		}
		if val.Bool {
			s = "true"
		} else {
			s = "false"
		}

	case pgtype.Timestamp:
		if !val.Valid {
			return NullValue
		}
		if val.InfinityModifier != pgtype.Finite {
			return val.InfinityModifier.String()
		}
		s = formatTimestamp(val.Time, false)

	case pgtype.Timestamptz:
		if !val.Valid {
			return NullValue
		}
		if val.InfinityModifier != pgtype.Finite {
			return val.InfinityModifier.String()
		}
		s = formatTimestamp(val.Time, true)

	case pgtype.Date:
		if !val.Valid {
			return NullValue
		}
		if val.InfinityModifier != pgtype.Finite {
			return val.InfinityModifier.String()
		}
		s = formatDate(val.Time)

	case pgtype.Time:
		if !val.Valid {
			return NullValue
		}
		s = formatTimeOfDay(val.Microseconds)

	case pgtype.Interval:
		if !val.Valid {
			return NullValue
		}
		// Format interval as ISO 8601 duration or human-readable
		s = formatInterval(val)

	case pgtype.UUID:
		if !val.Valid {
			return NullValue
		}
		// Format UUID as standard string
		s = fmt.Sprintf("%x-%x-%x-%x-%x",
			val.Bytes[0:4], val.Bytes[4:6], val.Bytes[6:8],
			val.Bytes[8:10], val.Bytes[10:16])

	case []interface{}, map[string]interface{}:
		// Complex types (arrays, JSON objects) - serialize to JSON
		jsonBytes, err := json.Marshal(val)
		if err != nil {
			s = fmt.Sprintf("%v", val)
		} else {
			s = string(jsonBytes)
		}
	default:
		// For any other type, use default formatting
		s = fmt.Sprintf("%v", val)
	}

	// Escape special characters that would break TSV parsing, as the text
	// format of COPY does: a backslash first, so that the escapes added
	// below, and NullValue, stay unambiguous, then tabs, newlines and
	// carriage returns as literal backslash sequences
	s = strings.ReplaceAll(s, "\\", "\\\\")
	s = strings.ReplaceAll(s, "\t", "\\t")
	s = strings.ReplaceAll(s, "\n", "\\n")
	s = strings.ReplaceAll(s, "\r", "\\r")

	return s
}

// FormatResults converts query results to TSV format.
// Returns header row followed by data rows, tab-separated. columnTypes
// holds each column's PostgreSQL type OID, as FormatColumnValue takes it;
// it may be nil, or shorter than a row, when the types are not known.
func FormatResults(columnNames []string, columnTypes []uint32, results [][]interface{}) string {
	if len(columnNames) == 0 {
		return ""
	}

	var sb strings.Builder

	// Header row
	sb.WriteString(strings.Join(columnNames, "\t"))

	// Data rows
	for _, row := range results {
		sb.WriteString("\n")
		values := make([]string, len(row))
		for i, val := range row {
			var typeOID uint32
			if i < len(columnTypes) {
				typeOID = columnTypes[i]
			}
			values[i] = FormatColumnValue(val, typeOID)
		}
		sb.WriteString(strings.Join(values, "\t"))
	}

	return sb.String()
}

// BuildRow creates a single TSV row from string values.
// Values are escaped for TSV safety.
func BuildRow(values ...string) string {
	escaped := make([]string, len(values))
	for i, v := range values {
		escaped[i] = FormatValue(v)
	}
	return strings.Join(escaped, "\t")
}

// formatDate writes t's date as PostgreSQL does with DateStyle ISO, so a
// BC date reads as "0044-03-15 BC" rather than in astronomical years.
func formatDate(t time.Time) string {
	year, bc := postgresYear(t)
	s := fmt.Sprintf("%04d", year) + t.Format("-01-02")
	if bc {
		s += " BC"
	}
	return s
}

// formatTimestamp writes t as PostgreSQL does with DateStyle ISO, keeping
// any fractional seconds, and with withZone, t's offset from UTC as
// "+HH", "+HH:MM" or "+HH:MM:SS", whichever is the shortest exact form.
func formatTimestamp(t time.Time, withZone bool) string {
	year, bc := postgresYear(t)
	s := fmt.Sprintf("%04d", year) + t.Format("-01-02 15:04:05.999999")
	if withZone {
		s += formatUTCOffset(t)
	}
	if bc {
		s += " BC"
	}
	return s
}

// postgresYear converts t's astronomical year, in which 0 is 1 BC, to the
// year PostgreSQL writes, with whether it is BC.
func postgresYear(t time.Time) (int, bool) {
	year := t.Year()
	if year <= 0 {
		return 1 - year, true
	}
	return year, false
}

// formatUTCOffset writes t's offset from UTC as PostgreSQL does.
func formatUTCOffset(t time.Time) string {
	_, offset := t.Zone()
	sign := "+"
	if offset < 0 {
		sign = "-"
		offset = -offset
	}
	hours, minutes, seconds := offset/3600, offset/60%60, offset%60
	s := fmt.Sprintf("%s%02d", sign, hours)
	if minutes != 0 || seconds != 0 {
		s += fmt.Sprintf(":%02d", minutes)
	}
	if seconds != 0 {
		s += fmt.Sprintf(":%02d", seconds)
	}
	return s
}

// formatTimeOfDay writes a time of day, given in microseconds since
// midnight, as PostgreSQL does: "HH:MM:SS", with any fractional seconds
// and without trailing zeros.
func formatTimeOfDay(microseconds int64) string {
	seconds := microseconds / 1000000
	s := fmt.Sprintf("%02d:%02d:%02d",
		seconds/3600, seconds/60%60, seconds%60)
	if fraction := microseconds % 1000000; fraction != 0 {
		s += strings.TrimRight(fmt.Sprintf(".%06d", fraction), "0")
	}
	return s
}

// formatNumeric converts a PostgreSQL numeric value (Int * 10^Exp) to string.
// Handles arbitrary precision decimals correctly.
func formatNumeric(intVal *big.Int, exp int32) string {
	if intVal == nil {
		return "0"
	}

	// Get the string representation of the integer part
	intStr := intVal.String()

	// Handle negative numbers
	negative := false
	if intStr != "" && intStr[0] == '-' {
		negative = true
		intStr = intStr[1:]
	}

	if exp >= 0 {
		// Positive exponent: append zeros
		result := intStr + strings.Repeat("0", int(exp))
		if negative {
			return "-" + result
		}
		return result
	}

	// Negative exponent: insert decimal point
	decimalPlaces := int(-exp)

	// Pad with leading zeros if necessary
	for len(intStr) <= decimalPlaces {
		intStr = "0" + intStr
	}

	// Insert decimal point
	insertPos := len(intStr) - decimalPlaces
	result := intStr[:insertPos] + "." + intStr[insertPos:]

	// Remove trailing zeros after decimal point (optional, for cleaner output)
	// result = strings.TrimRight(result, "0")
	// result = strings.TrimRight(result, ".")

	if negative {
		return "-" + result
	}
	return result
}

// formatInterval converts a PostgreSQL interval to a human-readable string.
func formatInterval(val pgtype.Interval) string {
	var parts []string

	if val.Months != 0 {
		years := val.Months / 12
		months := val.Months % 12
		if years != 0 {
			parts = append(parts, fmt.Sprintf("%d year(s)", years))
		}
		if months != 0 {
			parts = append(parts, fmt.Sprintf("%d month(s)", months))
		}
	}

	if val.Days != 0 {
		parts = append(parts, fmt.Sprintf("%d day(s)", val.Days))
	}

	if val.Microseconds != 0 {
		// Convert microseconds to hours, minutes, seconds
		totalSeconds := val.Microseconds / 1000000
		hours := totalSeconds / 3600
		minutes := (totalSeconds % 3600) / 60
		seconds := totalSeconds % 60
		microsRemainder := val.Microseconds % 1000000

		if hours != 0 {
			parts = append(parts, fmt.Sprintf("%d hour(s)", hours))
		}
		if minutes != 0 {
			parts = append(parts, fmt.Sprintf("%d minute(s)", minutes))
		}
		if seconds != 0 || microsRemainder != 0 {
			if microsRemainder != 0 {
				parts = append(parts, fmt.Sprintf("%d.%06d second(s)", seconds, microsRemainder))
			} else {
				parts = append(parts, fmt.Sprintf("%d second(s)", seconds))
			}
		}
	}

	if len(parts) == 0 {
		return "0"
	}

	return strings.Join(parts, " ")
}
