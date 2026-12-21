/*-------------------------------------------------------------------------
 *
 * pgEdge Natural Language Agent
 *
 * Copyright (c) 2025 - 2026, pgEdge, Inc.
 * This software is released under The PostgreSQL License
 *
 *-------------------------------------------------------------------------
 */

package elicitation

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"pgedge-postgres-mcp/internal/secretfile"
)

// StateTTL is how long a requestState stays valid after it is issued.
const StateTTL = 10 * time.Minute

// KeyPurpose is the HKDF info string for the requestState signing key.
const KeyPurpose = "pgedge-postgres-mcp/elicitation/request-state/v1"

// stateVersion prefixes every requestState so the format can change
// later without an old state being misread as a new one.
const stateVersion = "v1"

// maxStateLength bounds the requestState a client may send back, so a
// hostile one cannot make the server decode and hash an arbitrarily large
// value. A real state is a few hundred bytes plus the carried answers.
const maxStateLength = 64 * 1024

// ErrInvalidState is returned when a requestState cannot be trusted:
// malformed, badly signed, expired, or issued for a different principal,
// tool or set of arguments.
var ErrInvalidState = errors.New("invalid or expired requestState")

// Binding is what a requestState is tied to. A retry is accepted only if
// it presents the same binding.
type Binding struct {
	// Principal identifies the authenticated caller.
	Principal string

	// Tool is the tool name.
	Tool string

	// Arguments are the tool call's arguments.
	Arguments map[string]interface{}
}

// claims is the signed payload of a requestState. The principal is
// stored as a digest so the state does not reveal a token hash or user
// name to whoever holds it.
type claims struct {
	Principal string              `json:"p"`
	Tool      string              `json:"t"`
	Args      string              `json:"a"`
	IssuedAt  int64               `json:"iat"`
	Expires   int64               `json:"exp"`
	Asked     []string            `json:"k,omitempty"`
	Answers   map[string]Response `json:"r,omitempty"`
}

// Signer issues and verifies requestState values with HMAC-SHA256. It
// holds no other state, so replicas that share the secret file can verify
// each other's states.
type Signer struct {
	key []byte
	now func() time.Time
}

// NewSigner returns a Signer whose key is derived from the server's
// secret (the decoded contents of secret_file).
func NewSigner(secret []byte) (*Signer, error) {
	key, err := secretfile.DeriveKey(secret, KeyPurpose)
	if err != nil {
		return nil, err
	}
	return &Signer{key: key, now: time.Now}, nil
}

// SetClock replaces the signer's clock; for tests.
func (s *Signer) SetClock(now func() time.Time) {
	s.now = now
}

// Issue returns a requestState bound to b that records which request
// keys were asked in this round and carries the answers already given in
// earlier rounds, so a handler asking several questions in turn sees all
// of the answers on the final retry.
func (s *Signer) Issue(b Binding, asked []string, answers map[string]Response) (string, error) {
	argsHash, err := ArgumentsHash(b.Arguments)
	if err != nil {
		return "", err
	}
	now := s.now()
	c := claims{
		Principal: principalDigest(b.Principal),
		Tool:      b.Tool,
		Args:      argsHash,
		IssuedAt:  now.Unix(),
		Expires:   now.Add(StateTTL).Unix(),
		Asked:     asked,
		Answers:   answers,
	}
	payload, err := json.Marshal(c)
	if err != nil {
		return "", err
	}
	body := stateVersion + "." + base64.RawURLEncoding.EncodeToString(payload)
	state := body + "." + base64.RawURLEncoding.EncodeToString(s.mac(body))
	// Verify refuses anything longer, so a state this size could never
	// be used; fail now rather than send the client a dead end.
	if len(state) > maxStateLength {
		return "", fmt.Errorf("requestState would be %d bytes, over the %d byte limit; "+
			"the answers carried from earlier rounds are too large", len(state), maxStateLength)
	}
	return state, nil
}

// Verify checks a requestState against b. On success it returns the
// request keys asked in the round that issued it and the answers carried
// from earlier rounds. Every failure returns an error wrapping
// ErrInvalidState.
func (s *Signer) Verify(state string, b Binding) ([]string, map[string]Response, error) {
	c, err := s.decode(state)
	if err != nil {
		return nil, nil, err
	}
	if err := s.checkClaims(c, b); err != nil {
		return nil, nil, err
	}
	return c.Asked, c.Answers, nil
}

// decode checks a requestState's size, format and signature, and returns
// its claims.
func (s *Signer) decode(state string) (*claims, error) {
	if len(state) > maxStateLength {
		return nil, fmt.Errorf("%w: too long", ErrInvalidState)
	}
	parts := strings.Split(state, ".")
	if len(parts) != 3 || parts[0] != stateVersion {
		return nil, fmt.Errorf("%w: unrecognised format", ErrInvalidState)
	}
	body := parts[0] + "." + parts[1]
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil || !hmac.Equal(sig, s.mac(body)) {
		return nil, fmt.Errorf("%w: bad signature", ErrInvalidState)
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, fmt.Errorf("%w: unrecognised format", ErrInvalidState)
	}
	var c claims
	if err := json.Unmarshal(payload, &c); err != nil {
		return nil, fmt.Errorf("%w: unrecognised format", ErrInvalidState)
	}
	return &c, nil
}

// checkClaims checks that verified claims are unexpired and match b.
func (s *Signer) checkClaims(c *claims, b Binding) error {
	if !s.now().Before(time.Unix(c.Expires, 0)) {
		return fmt.Errorf("%w: expired", ErrInvalidState)
	}
	if !hmac.Equal([]byte(c.Principal), []byte(principalDigest(b.Principal))) {
		return fmt.Errorf("%w: issued to a different principal", ErrInvalidState)
	}
	if c.Tool != b.Tool {
		return fmt.Errorf("%w: issued for a different tool", ErrInvalidState)
	}
	argsHash, err := ArgumentsHash(b.Arguments)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidState, err)
	}
	if c.Args != argsHash {
		return fmt.Errorf("%w: issued for different arguments", ErrInvalidState)
	}
	return nil
}

func (s *Signer) mac(body string) []byte {
	m := hmac.New(sha256.New, s.key)
	m.Write([]byte(body))
	return m.Sum(nil)
}

// ArgumentsHash returns a hex SHA-256 digest of the canonical JSON form
// of args. encoding/json writes map keys in sorted order at every level,
// and arguments decoded from JSON hold only maps, slices, strings,
// float64s, booleans and nil, so equal arguments always produce the same
// digest however the client ordered or spaced them. A nil map and an
// empty one are the same.
func ArgumentsHash(args map[string]interface{}) (string, error) {
	if args == nil {
		args = map[string]interface{}{}
	}
	data, err := json.Marshal(args)
	if err != nil {
		return "", fmt.Errorf("cannot canonicalise tool arguments: %w", err)
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}

func principalDigest(principal string) string {
	sum := sha256.Sum256([]byte("principal:" + principal))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}
