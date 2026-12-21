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
	"io"
	"io/fs"
	"os"
	"strings"
	"syscall"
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

	data, err := readFile(path)
	if err != nil {
		return nil, err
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

// readFile opens path once, checks the open file and reads it, so the
// checks and the read always apply to the same file even if the path is
// replaced in between. It refuses a file that is not a regular file, is
// readable or writable by group or other users, or is too large to be a
// secret file. The non-blocking open stops a FIFO from hanging startup.
func readFile(path string) ([]byte, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, fmt.Errorf("secret file %s: %w", path, err)
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return nil, fmt.Errorf("secret file %s: %w", path, err)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("secret file %s is not a regular file", path)
	}
	if perm := info.Mode().Perm(); perm&0o077 != 0 {
		return nil, fmt.Errorf("insecure permissions on secret file %s: %04o "+
			"(expected 0600 or stricter); run: chmod 600 %s", path, perm, path)
	}

	data, err := io.ReadAll(io.LimitReader(f, maxFileSize+1))
	if err != nil {
		return nil, fmt.Errorf("failed to read secret file %s: %w", path, err)
	}
	if len(data) > maxFileSize {
		return nil, fmt.Errorf("secret file %s is too large to be a secret file", path)
	}
	return data, nil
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
