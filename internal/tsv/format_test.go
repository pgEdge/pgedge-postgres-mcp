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
	"math/big"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
)

func TestFormatValue(t *testing.T) {
	tests := []struct {
		name     string
		input    interface{}
		expected string
	}{
		{"nil value", nil, `\N`},
		{"empty string", "", ""},
		{"simple string", "hello", "hello"},
		{"string with tab", "hello\tworld", "hello\\tworld"},
		{"string with newline", "hello\nworld", "hello\\nworld"},
		{"string with carriage return", "hello\rworld", "hello\\rworld"},
		{"string with backslash", `a\b`, `a\\b`},
		{"string reading as NULL", `\N`, `\\N`},
		{"string with escaped tab", `a\tb`, `a\\tb`},
		{"integer", 42, "42"},
		{"negative integer", -17, "-17"},
		{"int64", int64(9223372036854775807), "9223372036854775807"},
		{"float64", 3.14159, "3.14159"},
		{"bool true", true, "true"},
		{"bool false", false, "false"},
		{"byte slice", []byte("bytes"), "bytes"},
		{"array", []interface{}{"a", "b"}, `["a","b"]`},
		{"map", map[string]interface{}{"key": "value"}, `{"key":"value"}`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := FormatValue(tt.input)
			if result != tt.expected {
				t.Errorf("FormatValue(%v) = %q, want %q", tt.input, result, tt.expected)
			}
		})
	}
}

func TestFormatValue_Time(t *testing.T) {
	testTime := time.Date(2024, 1, 15, 10, 30, 0, 0, time.UTC)
	result := FormatValue(testTime)
	expected := "2024-01-15 10:30:00+00"

	if result != expected {
		t.Errorf("FormatValue(time) = %q, want %q", result, expected)
	}
}

// TestFormatColumnValue_Temporal covers the time.Time, pgtype.Time and
// pgtype.InfinityModifier values pgx's rows.Values() returns for date,
// time, timestamp and timestamptz columns, which should read as
// PostgreSQL writes them with DateStyle ISO.
func TestFormatColumnValue_Temporal(t *testing.T) {
	chicago := time.FixedZone("CST", -6*3600)
	kolkata := time.FixedZone("IST", 5*3600+30*60)
	lmt := time.FixedZone("LMT", -(5*3600 + 50*60 + 36))

	tests := []struct {
		name     string
		input    interface{}
		typeOID  uint32
		expected string
	}{
		{"date", time.Date(2026, 11, 10, 0, 0, 0, 0, time.UTC),
			pgtype.DateOID, "2026-11-10"},
		{"date BC", time.Date(-43, 3, 15, 0, 0, 0, 0, time.UTC),
			pgtype.DateOID, "0044-03-15 BC"},
		{"date 1 BC", time.Date(0, 1, 1, 0, 0, 0, 0, time.UTC),
			pgtype.DateOID, "0001-01-01 BC"},
		{"date infinity", pgtype.Infinity,
			pgtype.DateOID, "infinity"},
		{"timestamp", time.Date(2026, 11, 10, 14, 30, 0, 0, time.UTC),
			pgtype.TimestampOID, "2026-11-10 14:30:00"},
		{"timestamp fractional seconds",
			time.Date(2026, 11, 10, 14, 30, 0, 123456000, time.UTC),
			pgtype.TimestampOID, "2026-11-10 14:30:00.123456"},
		{"timestamp trailing zeros trimmed",
			time.Date(2026, 11, 10, 14, 30, 0, 120000000, time.UTC),
			pgtype.TimestampOID, "2026-11-10 14:30:00.12"},
		{"timestamp BC", time.Date(-43, 3, 15, 12, 0, 0, 0, time.UTC),
			pgtype.TimestampOID, "0044-03-15 12:00:00 BC"},
		{"timestamp -infinity", pgtype.NegativeInfinity,
			pgtype.TimestampOID, "-infinity"},
		{"timestamptz", time.Date(2026, 11, 10, 13, 30, 0, 0, chicago),
			pgtype.TimestamptzOID, "2026-11-10 13:30:00-06"},
		{"timestamptz fractional seconds and half-hour offset",
			time.Date(2026, 11, 10, 14, 30, 0, 123456000, kolkata),
			pgtype.TimestamptzOID, "2026-11-10 14:30:00.123456+05:30"},
		{"timestamptz offset with seconds",
			time.Date(1850, 1, 1, 0, 0, 0, 0, lmt),
			pgtype.TimestamptzOID, "1850-01-01 00:00:00-05:50:36"},
		{"timestamptz UTC", time.Date(2026, 11, 10, 19, 30, 0, 0, time.UTC),
			pgtype.TimestamptzOID, "2026-11-10 19:30:00+00"},
		{"timestamptz BC", time.Date(-43, 3, 15, 12, 0, 0, 0, time.UTC),
			pgtype.TimestamptzOID, "0044-03-15 12:00:00+00 BC"},
		{"time", pgtype.Time{Microseconds: 52200000000, Valid: true},
			pgtype.TimeOID, "14:30:00"},
		{"time fractional seconds",
			pgtype.Time{Microseconds: 52200123456, Valid: true},
			pgtype.TimeOID, "14:30:00.123456"},
		{"time trailing zeros trimmed",
			pgtype.Time{Microseconds: 52200120000, Valid: true},
			pgtype.TimeOID, "14:30:00.12"},
		{"time midnight", pgtype.Time{Valid: true},
			pgtype.TimeOID, "00:00:00"},
		{"time 24:00", pgtype.Time{Microseconds: 86400000000, Valid: true},
			pgtype.TimeOID, "24:00:00"},
		{"time null", pgtype.Time{}, pgtype.TimeOID, NullValue},
		{"null date", nil, pgtype.DateOID, NullValue},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			result := FormatColumnValue(tt.input, tt.typeOID)
			if result != tt.expected {
				t.Errorf("FormatColumnValue(%v, %d) = %q, want %q",
					tt.input, tt.typeOID, result, tt.expected)
			}
		})
	}
}

func TestFormatResults(t *testing.T) {
	columnNames := []string{"id", "name", "active"}
	results := [][]interface{}{
		{1, "Alice", true},
		{2, "Bob", false},
	}

	result := FormatResults(columnNames, nil, results)
	expected := "id\tname\tactive\n1\tAlice\ttrue\n2\tBob\tfalse"

	if result != expected {
		t.Errorf("FormatResults() = %q, want %q", result, expected)
	}
}

func TestFormatResults_TypesAndNulls(t *testing.T) {
	columnNames := []string{"id", "d", "ts", "v"}
	columnTypes := []uint32{pgtype.Int4OID, pgtype.DateOID, pgtype.TimestampOID}
	results := [][]interface{}{
		{1, time.Date(2026, 11, 10, 0, 0, 0, 0, time.UTC),
			time.Date(2026, 11, 10, 14, 30, 0, 0, time.UTC), nil},
		{2, nil, nil, ""},
	}

	// The last column has no type, as a short columnTypes allows
	result := FormatResults(columnNames, columnTypes, results)
	expected := "id\td\tts\tv\n" +
		"1\t2026-11-10\t2026-11-10 14:30:00\t\\N\n" +
		"2\t\\N\t\\N\t"

	if result != expected {
		t.Errorf("FormatResults() = %q, want %q", result, expected)
	}
}

func TestFormatResults_Empty(t *testing.T) {
	result := FormatResults([]string{}, nil, nil)
	if result != "" {
		t.Errorf("FormatResults(empty) = %q, want empty string", result)
	}
}

func TestBuildRow(t *testing.T) {
	result := BuildRow("a", "b\tc", "d")
	expected := "a\tb\\tc\td"

	if result != expected {
		t.Errorf("BuildRow() = %q, want %q", result, expected)
	}
}

func TestFormatValue_PgTypeNumeric(t *testing.T) {
	tests := []struct {
		name     string
		input    pgtype.Numeric
		expected string
	}{
		{
			name:     "null numeric",
			input:    pgtype.Numeric{Valid: false},
			expected: NullValue,
		},
		{
			name:     "NaN",
			input:    pgtype.Numeric{Valid: true, NaN: true},
			expected: "NaN",
		},
		{
			name:     "positive infinity",
			input:    pgtype.Numeric{Valid: true, InfinityModifier: pgtype.Infinity},
			expected: "Infinity",
		},
		{
			name:     "negative infinity",
			input:    pgtype.Numeric{Valid: true, InfinityModifier: pgtype.NegativeInfinity},
			expected: "-Infinity",
		},
		{
			name:     "integer 12345",
			input:    pgtype.Numeric{Valid: true, Int: big.NewInt(12345), Exp: 0},
			expected: "12345",
		},
		{
			name:     "decimal 123.45 (Int=12345, Exp=-2)",
			input:    pgtype.Numeric{Valid: true, Int: big.NewInt(12345), Exp: -2},
			expected: "123.45",
		},
		{
			name:     "decimal 0.00123 (Int=123, Exp=-5)",
			input:    pgtype.Numeric{Valid: true, Int: big.NewInt(123), Exp: -5},
			expected: "0.00123",
		},
		{
			name:     "large number with positive exp (Int=5, Exp=3)",
			input:    pgtype.Numeric{Valid: true, Int: big.NewInt(5), Exp: 3},
			expected: "5000",
		},
		{
			name:     "negative decimal -99.99",
			input:    pgtype.Numeric{Valid: true, Int: big.NewInt(-9999), Exp: -2},
			expected: "-99.99",
		},
		{
			name:     "zero",
			input:    pgtype.Numeric{Valid: true, Int: big.NewInt(0), Exp: 0},
			expected: "0",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := FormatValue(tt.input)
			if result != tt.expected {
				t.Errorf("FormatValue(%+v) = %q, want %q", tt.input, result, tt.expected)
			}
		})
	}
}

func TestFormatValue_PgTypeInt(t *testing.T) {
	tests := []struct {
		name     string
		input    interface{}
		expected string
	}{
		{
			name:     "Int8 valid",
			input:    pgtype.Int8{Int64: 9223372036854775807, Valid: true},
			expected: "9223372036854775807",
		},
		{
			name:     "Int8 null",
			input:    pgtype.Int8{Valid: false},
			expected: NullValue,
		},
		{
			name:     "Int4 valid",
			input:    pgtype.Int4{Int32: 2147483647, Valid: true},
			expected: "2147483647",
		},
		{
			name:     "Int2 valid",
			input:    pgtype.Int2{Int16: 32767, Valid: true},
			expected: "32767",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := FormatValue(tt.input)
			if result != tt.expected {
				t.Errorf("FormatValue(%+v) = %q, want %q", tt.input, result, tt.expected)
			}
		})
	}
}

func TestFormatValue_PgTypeTimestamp(t *testing.T) {
	testTime := time.Date(2024, 6, 15, 14, 30, 45, 0, time.UTC)

	tests := []struct {
		name     string
		input    interface{}
		expected string
	}{
		{
			name:     "Timestamp valid",
			input:    pgtype.Timestamp{Time: testTime, Valid: true},
			expected: "2024-06-15 14:30:45",
		},
		{
			name:     "Timestamp infinity",
			input:    pgtype.Timestamp{InfinityModifier: pgtype.Infinity, Valid: true},
			expected: "infinity",
		},
		{
			name:     "Timestamp null",
			input:    pgtype.Timestamp{Valid: false},
			expected: NullValue,
		},
		{
			name:     "Timestamptz valid",
			input:    pgtype.Timestamptz{Time: testTime, Valid: true},
			expected: "2024-06-15 14:30:45+00",
		},
		{
			name:     "Date valid",
			input:    pgtype.Date{Time: testTime, Valid: true},
			expected: "2024-06-15",
		},
		{
			name:     "Date BC",
			input:    pgtype.Date{Time: time.Date(-43, 3, 15, 0, 0, 0, 0, time.UTC), Valid: true},
			expected: "0044-03-15 BC",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := FormatValue(tt.input)
			if result != tt.expected {
				t.Errorf("FormatValue(%+v) = %q, want %q", tt.input, result, tt.expected)
			}
		})
	}
}

func TestFormatValue_PgTypeUUID(t *testing.T) {
	uuid := pgtype.UUID{
		Bytes: [16]byte{0x55, 0x0e, 0x84, 0x00, 0xe2, 0x9b, 0x41, 0xd4, 0xa7, 0x16, 0x44, 0x66, 0x55, 0x44, 0x00, 0x00},
		Valid: true,
	}

	result := FormatValue(uuid)
	expected := "550e8400-e29b-41d4-a716-446655440000"

	if result != expected {
		t.Errorf("FormatValue(UUID) = %q, want %q", result, expected)
	}

	// Test null UUID
	nullUUID := pgtype.UUID{Valid: false}
	if result := FormatValue(nullUUID); result != NullValue {
		t.Errorf("FormatValue(null UUID) = %q, want %q", result, NullValue)
	}
}

func TestFormatValue_PgTypeInterval(t *testing.T) {
	tests := []struct {
		name     string
		input    pgtype.Interval
		expected string
	}{
		{
			name:     "null interval",
			input:    pgtype.Interval{Valid: false},
			expected: NullValue,
		},
		{
			name:     "zero interval",
			input:    pgtype.Interval{Valid: true},
			expected: "0",
		},
		{
			name:     "1 day",
			input:    pgtype.Interval{Days: 1, Valid: true},
			expected: "1 day(s)",
		},
		{
			name:     "2 hours",
			input:    pgtype.Interval{Microseconds: 2 * 3600 * 1000000, Valid: true},
			expected: "2 hour(s)",
		},
		{
			name:     "1 year 2 months",
			input:    pgtype.Interval{Months: 14, Valid: true},
			expected: "1 year(s) 2 month(s)",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := FormatValue(tt.input)
			if result != tt.expected {
				t.Errorf("FormatValue(%+v) = %q, want %q", tt.input, result, tt.expected)
			}
		})
	}
}
