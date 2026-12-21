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
	"bytes"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeSecret(t *testing.T, content string, perm os.FileMode) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "test.secret")
	if err := os.WriteFile(path, []byte(content), perm); err != nil {
		t.Fatalf("write secret file: %v", err)
	}
	// WriteFile is subject to the umask; set the mode explicitly.
	if err := os.Chmod(path, perm); err != nil {
		t.Fatalf("chmod secret file: %v", err)
	}
	return path
}

func TestLoad(t *testing.T) {
	t.Parallel()
	valid := bytes.Repeat([]byte{0x42}, Size)
	encoded := base64.StdEncoding.EncodeToString(valid)

	tests := []struct {
		name    string
		content string
		perm    os.FileMode
		wantErr string
	}{
		{name: "valid", content: encoded, perm: 0o600},
		{name: "valid with trailing newline", content: encoded + "\n", perm: 0o600},
		{name: "owner read only", content: encoded, perm: 0o400},
		{name: "group readable", content: encoded, perm: 0o640, wantErr: "insecure permissions"},
		{name: "world readable", content: encoded, perm: 0o604, wantErr: "insecure permissions"},
		{name: "not base64", content: "not base64!", perm: 0o600, wantErr: "valid base64"},
		{name: "too short", content: base64.StdEncoding.EncodeToString(valid[:16]), perm: 0o600, wantErr: "expected 32"},
		{name: "too large", content: strings.Repeat("A", maxFileSize+4), perm: 0o600, wantErr: "too large"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			path := writeSecret(t, tt.content, tt.perm)
			got, err := Load(path)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("Load error = %v, want one containing %q", err, tt.wantErr)
				}
				if IsNotExist(err) {
					t.Errorf("IsNotExist(%v) = true for a file that exists", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if !bytes.Equal(got, valid) {
				t.Errorf("Load returned %x, want %x", got, valid)
			}
		})
	}
}

func TestLoad_Missing(t *testing.T) {
	t.Parallel()
	for _, path := range []string{"", filepath.Join(t.TempDir(), "absent.secret")} {
		_, err := Load(path)
		if !IsNotExist(err) {
			t.Errorf("Load(%q) error = %v, want a not-exist error", path, err)
		}
	}
}

func TestLoad_Directory(t *testing.T) {
	t.Parallel()
	_, err := Load(t.TempDir())
	if err == nil || IsNotExist(err) {
		t.Fatalf("Load(directory) error = %v, want a not-a-regular-file error", err)
	}
}

func TestDeriveKey(t *testing.T) {
	t.Parallel()
	secret := bytes.Repeat([]byte{0x01}, Size)

	a1, err := DeriveKey(secret, "purpose-a")
	if err != nil {
		t.Fatalf("DeriveKey: %v", err)
	}
	a2, _ := DeriveKey(secret, "purpose-a")
	b, _ := DeriveKey(secret, "purpose-b")
	if len(a1) != Size {
		t.Errorf("key length = %d, want %d", len(a1), Size)
	}
	if !bytes.Equal(a1, a2) {
		t.Error("DeriveKey is not deterministic")
	}
	if bytes.Equal(a1, b) {
		t.Error("different purposes produced the same key")
	}
	if bytes.Equal(a1, secret) {
		t.Error("derived key equals the secret")
	}

	if _, err := DeriveKey(secret[:16], "purpose-a"); err == nil {
		t.Error("DeriveKey accepted a short secret")
	}
	if _, err := DeriveKey(secret, ""); err == nil {
		t.Error("DeriveKey accepted an empty purpose")
	}
}
