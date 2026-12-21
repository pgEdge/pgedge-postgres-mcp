/*-------------------------------------------------------------------------
 *
 * pgEdge Natural Language Agent
 *
 * Copyright (c) 2025 - 2026, pgEdge, Inc.
 * This software is released under The PostgreSQL License
 *
 *-------------------------------------------------------------------------
 */

// Package secretfile loads the server's secret file (the secret_file
// setting) and derives purpose-specific keys from it.
//
// The file holds a base64-encoded 256-bit random value. The server never
// creates it: an operator generates it once, for example with
// "openssl rand -base64 32", and every replica of a deployment shares the
// same file. Each feature derives its own key from the secret with HKDF,
// so no two features ever use the same key material.
package secretfile

import (
	"crypto/hkdf"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
)

// Size is the required length of the decoded secret, in bytes.
const Size = 32

// maxFileSize bounds how much of the file is read; a valid file is a
// little over 44 bytes, so anything far larger is not a secret file.
const maxFileSize = 4096

// Load reads and validates the secret file at path.
//
// It refuses a file that group or other users can read or write, a file
// that is not valid base64, or one whose decoded length is not Size. A
// missing file is reported with an error that matches fs.ErrNotExist, so
// a caller can tell "not configured" apart from "configured badly".
func Load(path string) ([]byte, error) {
	if path == "" {
		return nil, fmt.Errorf("secret file path is empty: %w", fs.ErrNotExist)
	}

	if err := checkFile(path); err != nil {
		return nil, err
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("failed to read secret file %s: %w", path, err)
	}

	secret, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(data)))
	if err != nil {
		return nil, fmt.Errorf("secret file %s does not contain valid base64", path)
	}
	if len(secret) != Size {
		return nil, fmt.Errorf("secret file %s holds %d bytes once decoded; "+
			"expected %d", path, len(secret), Size)
	}
	return secret, nil
}

// checkFile refuses a path that is missing, not a regular file, readable
// or writable by group or other users, or too large to be a secret file.
func checkFile(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("secret file %s: %w", path, err)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("secret file %s is not a regular file", path)
	}
	if perm := info.Mode().Perm(); perm&0o077 != 0 {
		return fmt.Errorf("insecure permissions on secret file %s: %04o "+
			"(expected 0600 or stricter); run: chmod 600 %s", path, perm, path)
	}
	if info.Size() > maxFileSize {
		return fmt.Errorf("secret file %s is too large to be a secret file", path)
	}
	return nil
}

// IsNotExist reports whether err came from Load finding no secret file.
func IsNotExist(err error) bool {
	return errors.Is(err, fs.ErrNotExist)
}

// DeriveKey derives a Size-byte key for one purpose from secret, using
// HKDF with SHA-256. purpose is the HKDF info string; each feature uses
// its own, so keys for different features are independent.
func DeriveKey(secret []byte, purpose string) ([]byte, error) {
	if len(secret) != Size {
		return nil, fmt.Errorf("secret must be %d bytes, got %d", Size, len(secret))
	}
	if purpose == "" {
		return nil, errors.New("key purpose must not be empty")
	}
	return hkdf.Key(sha256.New, secret, nil, purpose, Size)
}
