//go:build unix

/*-------------------------------------------------------------------------
 *
 * pgEdge Natural Language Agent
 *
 * Copyright (c) 2025 - 2026, pgEdge, Inc.
 * This software is released under The PostgreSQL License
 *
 *-------------------------------------------------------------------------
 */

package secretfile

import (
	"path/filepath"
	"syscall"
	"testing"
)

// TestLoad_FIFO checks that a FIFO at the secret file path is refused
// rather than blocking startup waiting for a writer.
func TestLoad_FIFO(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "fifo.secret")
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Skipf("cannot create a FIFO here: %v", err)
	}
	_, err := Load(path)
	if err == nil || IsNotExist(err) {
		t.Fatalf("Load(FIFO) error = %v, want a not-a-regular-file error", err)
	}
}
