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
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// TestReadOnlySessionStateDoesNotPersist drives the real server binary to
// check that a read-only request cannot change session state that a later
// request on the same pooled connection inherits. Each case sends a SET that
// read-only mode must refuse, then a follow-up, then reads the state back.
//
// The scanner cases follow GHSA-x7f8-wj9r-jf84: with
// standard_conforming_strings off, or a client encoding of SJIS, the
// follow-up's set_config call is code to the server whilst the guard's
// scanner reads it as part of a string literal, so the guard lets it
// through. set_config on application_name stands in for dblink_exec, which
// had the same reach, because it shows code ran without needing dblink
// installed or a connection out of the server. Either the guard refusing the
// SET or the pool restoring the setting on release is enough to keep the
// follow-up harmless; the pool's part is tested on its own in
// TestAfterReleaseRestoresSessionState (internal/database).
func TestReadOnlySessionStateDoesNotPersist(t *testing.T) {
	connString := os.Getenv("TEST_PGEDGE_POSTGRES_CONNECTION_STRING")
	if connString == "" {
		t.Skip("TEST_PGEDGE_POSTGRES_CONNECTION_STRING not set")
	}

	ctx := context.Background()

	// A direct connection, outside the server, for the fixtures and for
	// the control checks that show each follow-up really is a bypass.
	admin, err := pgx.Connect(ctx, connString)
	if err != nil {
		t.Fatalf("failed to connect to database: %v", err)
	}
	defer func() { _ = admin.Close(context.Background()) }()

	var loginRole string
	var serverMajor int
	if err := admin.QueryRow(ctx,
		"SELECT session_user::text, current_setting('server_version_num')::int / 10000").Scan(&loginRole, &serverMajor); err != nil {
		t.Fatalf("failed to read the login role: %v", err)
	}

	// A role the login role is a member of, so that SET ROLE to it would
	// succeed if it reached the server. The name is unique to this run, and
	// only this role is dropped.
	otherRole := "mcp_test_role_" + strings.ReplaceAll(uuid.NewString(), "-", "_")
	if _, err := admin.Exec(ctx, "CREATE ROLE "+quoteIdentifier(otherRole)+" NOLOGIN"); err != nil {
		t.Fatalf("failed to create role: %v", err)
	}
	defer func() {
		_, _ = admin.Exec(context.Background(), "DROP ROLE "+quoteIdentifier(otherRole)) //nolint:errcheck // best-effort cleanup
	}()
	if _, err := admin.Exec(ctx,
		"GRANT "+quoteIdentifier(otherRole)+" TO "+quoteIdentifier(loginRole)); err != nil {
		t.Fatalf("failed to grant role: %v", err)
	}

	// Pin the server's pool to one connection, so that every request in a
	// case is served by the connection the first request tampered with.
	server, err := StartMCPServer(t, connString, "dummy-key-for-testing",
		"-config", writeSingleConnPoolConfig(t))
	if err != nil {
		t.Fatalf("failed to start server: %v", err)
	}
	defer func() { _ = server.Close() }()

	query := func(t *testing.T, sql string) (string, bool) {
		t.Helper()
		return callToolWithArgs(t, server, "query_database", map[string]interface{}{"query": sql})
	}

	// value runs a single-value query through the server and returns the
	// value, which is the last line of the TSV response.
	value := func(t *testing.T, sql string) string {
		t.Helper()
		text, isError := query(t, sql)
		if isError {
			t.Fatalf("query %q failed: %s", sql, text)
		}
		lines := strings.Split(strings.TrimSpace(text), "\n")
		return strings.TrimSpace(lines[len(lines)-1])
	}

	tests := []struct {
		name string
		// set is the statement read-only mode must refuse.
		set string
		// followUp is run after set; it is harmless unless set took effect.
		// marker is substituted for %s.
		followUp string
		// probe reads back the state set tried to change, and want is
		// the value it must hold.
		probe, want string
		// removedIn is the PostgreSQL major version from which the server
		// refuses set outright, so there is no bypass left to test.
		removedIn int
	}{
		{
			name:     "standard_conforming_strings off",
			set:      `SET "standard_conforming_strings" = off`,
			followUp: `SELECT 'x\'' , set_config('application_name', '%s', false) -- '`,
			probe:    "SELECT current_setting('standard_conforming_strings')",
			want:     "on",
			// PostgreSQL 19 refuses to turn it off (SQLSTATE 0A000).
			removedIn: 19,
		},
		{
			// In UTF8, A-acute is C3 81. Read as SJIS, C3 is a single-byte
			// character and 81 5C a double-byte one, which takes the
			// backslash with it, so the quote after it closes the literal.
			name:     "client_encoding SJIS",
			set:      "SET NAMES 'SJIS'",
			followUp: "SELECT E'Á\\' , set_config('application_name', '%s', false) -- '",
			probe:    "SELECT current_setting('client_encoding')",
			want:     "UTF8",
		},
		{
			name:     "quoted role",
			set:      `SET "role" = '` + otherRole + `'`,
			followUp: "SELECT 1",
			probe:    "SELECT current_user::text",
			want:     loginRole,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.removedIn != 0 && serverMajor >= tt.removedIn {
				t.Skipf("PostgreSQL %d and later refuse %q", tt.removedIn, tt.set)
			}
			marker := "mcp_marker_" + strings.ReplaceAll(uuid.NewString(), "-", "")
			followUp := strings.ReplaceAll(tt.followUp, "%s", marker)

			// Control: on a connection where the SET does take effect, the
			// follow-up must run its hidden code, or this case proves
			// nothing. The admin connection is reset afterwards so the
			// next case starts clean.
			if strings.Contains(tt.followUp, "set_config") {
				if _, err := admin.Exec(ctx, tt.set); err != nil {
					t.Fatalf("control: %q failed: %v", tt.set, err)
				}
				_, execErr := admin.Exec(ctx, followUp)
				var appName string
				readErr := admin.QueryRow(ctx,
					"SELECT current_setting('application_name')").Scan(&appName)
				if _, err := admin.Exec(ctx,
					"RESET standard_conforming_strings; RESET client_encoding; RESET application_name"); err != nil {
					t.Fatalf("control: failed to reset the admin connection: %v", err)
				}
				if execErr != nil || readErr != nil {
					t.Fatalf("control: follow-up failed: %v, %v", execErr, readErr)
				}
				if appName != marker {
					t.Fatalf("control: application_name = %q after %q and the follow-up, "+
						"want %q; the follow-up is not a bypass on this server", appName, tt.set, marker)
				}
			}

			if text, isError := query(t, tt.set); !isError {
				t.Errorf("%q was accepted on a read-only connection: %s", tt.set, text)
			}

			// The response is not asserted on: what matters is whether the
			// hidden code ran, which application_name shows below.
			query(t, followUp)

			if got := value(t, tt.probe); got != tt.want {
				t.Errorf("%q returned %q after %q, want %q", tt.probe, got, tt.set, tt.want)
			}
			if got := value(t, "SELECT current_setting('application_name')"); got == marker {
				t.Errorf("code hidden in a literal ran after %q", tt.set)
			}
		})
	}
}
