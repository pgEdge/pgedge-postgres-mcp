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

import "pgedge-postgres-mcp/internal/mcp"

// Annotations are hints that clients may use when deciding whether to ask for
// confirmation; the tools enforce their own behaviour regardless of what they
// advertise.

// readOnlyAnnotations returns the MCP tool annotations for a built-in tool
// that does not modify the database. openWorld should be true when the tool
// calls a service outside the server and its databases, such as an
// embedding provider, so that clients can tell the call may leave the
// deployment and may be billed.
func readOnlyAnnotations(openWorld bool) *mcp.ToolAnnotations {
	readOnly := true
	return &mcp.ToolAnnotations{
		ReadOnlyHint:  &readOnly,
		OpenWorldHint: &openWorld,
	}
}

// writeAnnotations returns the MCP tool annotations for a tool that may
// modify the database, and may do so destructively (by deleting or
// overwriting data), so that clients ask for confirmation before calling it.
func writeAnnotations(openWorld bool) *mcp.ToolAnnotations {
	readOnly := false
	destructive := true
	return &mcp.ToolAnnotations{
		ReadOnlyHint:    &readOnly,
		DestructiveHint: &destructive,
		OpenWorldHint:   &openWorld,
	}
}

// sessionStateAnnotations returns the MCP tool annotations for a tool that
// changes server-side session state without touching any data, such as
// select_database_connection, which changes the database that later calls
// run against. It is not read-only, so a client that caches tool behaviour
// or skips confirmation for read-only tools does not treat it as harmless,
// but it is not destructive, and repeating a call with the same arguments
// has no further effect.
//
// Only use this for a tool that writes no data at all. The CLI and web
// clients never ask for confirmation before a tool that sets destructiveHint
// false, so a tool that inserts or updates rows must use writeAnnotations
// even if its writes are purely additive, which is what the MCP
// specification otherwise allows destructiveHint false to mean.
func sessionStateAnnotations() *mcp.ToolAnnotations {
	readOnly := false
	destructive := false
	idempotent := true
	openWorld := false
	return &mcp.ToolAnnotations{
		ReadOnlyHint:    &readOnly,
		DestructiveHint: &destructive,
		IdempotentHint:  &idempotent,
		OpenWorldHint:   &openWorld,
	}
}
