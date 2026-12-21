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
	"bytes"
	"errors"
	"strings"
	"testing"
	"time"
)

func newTestSigner(t *testing.T, fill byte) *Signer {
	t.Helper()
	s, err := NewSigner(bytes.Repeat([]byte{fill}, 32))
	if err != nil {
		t.Fatalf("NewSigner: %v", err)
	}
	return s
}

func TestNewSigner_RejectsBadSecret(t *testing.T) {
	t.Parallel()
	if _, err := NewSigner([]byte("short")); err == nil {
		t.Error("NewSigner accepted a short secret")
	}
}

func TestSigner_RoundTrip(t *testing.T) {
	t.Parallel()
	s := newTestSigner(t, 1)
	b := Binding{
		Principal: "user:test",
		Tool:      "drop_table",
		Arguments: map[string]interface{}{"table": "t1", "opts": map[string]interface{}{"a": 1.0, "b": true}},
	}
	answers := map[string]Response{
		"first": {Action: ActionAccept, Content: map[string]interface{}{"confirm": true}},
	}
	state, err := s.Issue(b, []string{"second"}, answers)
	if err != nil {
		t.Fatalf("Issue: %v", err)
	}

	// The same arguments in a different order verify.
	b2 := b
	b2.Arguments = map[string]interface{}{"opts": map[string]interface{}{"b": true, "a": 1.0}, "table": "t1"}
	asked, carried, err := s.Verify(state, b2)
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if len(asked) != 1 || asked[0] != "second" {
		t.Errorf("asked = %v, want [second]", asked)
	}
	if v, ok := carried["first"].Bool("confirm"); !ok || !v {
		t.Errorf("carried answers = %v", carried)
	}
}

func TestSigner_Rejects(t *testing.T) {
	t.Parallel()
	start := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	s := newTestSigner(t, 1)
	s.SetClock(func() time.Time { return start })
	b := Binding{Principal: "user:test", Tool: "drop_table", Arguments: map[string]interface{}{"table": "t1"}}
	state, err := s.Issue(b, []string{"c"}, nil)
	if err != nil {
		t.Fatalf("Issue: %v", err)
	}
	parts := strings.Split(state, ".")

	expired := newTestSigner(t, 1)
	expired.SetClock(func() time.Time { return start.Add(StateTTL) })
	fresh := newTestSigner(t, 1)
	fresh.SetClock(func() time.Time { return start.Add(StateTTL - time.Second) })
	otherKey := newTestSigner(t, 2)
	otherKey.SetClock(func() time.Time { return start })

	tests := []struct {
		name    string
		signer  *Signer
		state   string
		binding Binding
		want    string
	}{
		{name: "just before expiry", signer: fresh, state: state, binding: b},
		{name: "expired", signer: expired, state: state, binding: b, want: "expired"},
		{name: "other key", signer: otherKey, state: state, binding: b, want: "bad signature"},
		{name: "tampered payload", signer: s, state: parts[0] + "." + parts[1] + "x." + parts[2], binding: b, want: "bad signature"},
		{name: "tampered signature", signer: s, state: parts[0] + "." + parts[1] + "." + parts[2][1:], binding: b, want: "bad signature"},
		{name: "wrong version", signer: s, state: "v0." + parts[1] + "." + parts[2], binding: b, want: "format"},
		{name: "garbage", signer: s, state: "garbage", binding: b, want: "format"},
		{name: "too long", signer: s, state: strings.Repeat("a", maxStateLength+1), binding: b, want: "too long"},
		{name: "other principal", signer: s, state: state,
			binding: Binding{Principal: "user:other", Tool: b.Tool, Arguments: b.Arguments}, want: "principal"},
		{name: "other tool", signer: s, state: state,
			binding: Binding{Principal: b.Principal, Tool: "other_tool", Arguments: b.Arguments}, want: "tool"},
		{name: "other arguments", signer: s, state: state,
			binding: Binding{Principal: b.Principal, Tool: b.Tool, Arguments: map[string]interface{}{"table": "t2"}}, want: "arguments"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, _, err := tt.signer.Verify(tt.state, tt.binding)
			if tt.want == "" {
				if err != nil {
					t.Fatalf("Verify: %v", err)
				}
				return
			}
			if !errors.Is(err, ErrInvalidState) || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("Verify error = %v, want ErrInvalidState mentioning %q", err, tt.want)
			}
		})
	}
}

func TestArgumentsHash_NilEqualsEmpty(t *testing.T) {
	t.Parallel()
	a, err := ArgumentsHash(nil)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := ArgumentsHash(map[string]interface{}{})
	if a != b {
		t.Error("nil and empty arguments hash differently")
	}
}

// TestSigner_IssueRefusesOversizedState checks that Issue never returns a
// state Verify would refuse for its length.
func TestSigner_IssueRefusesOversizedState(t *testing.T) {
	t.Parallel()
	s := newTestSigner(t, 1)
	b := Binding{Principal: "user:test", Tool: "drop_table"}
	big := map[string]Response{
		"note": {Action: ActionAccept, Content: map[string]interface{}{"text": strings.Repeat("x", maxStateLength)}},
	}
	if _, err := s.Issue(b, []string{"c"}, big); err == nil {
		t.Fatal("Issue returned a state over the verification limit")
	}
	small := map[string]Response{"note": {Action: ActionAccept}}
	state, err := s.Issue(b, []string{"c"}, small)
	if err != nil {
		t.Fatalf("Issue: %v", err)
	}
	if _, _, err := s.Verify(state, b); err != nil {
		t.Fatalf("Verify: %v", err)
	}
}
