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
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
)

var confirmSchema = map[string]interface{}{
	"type": "object",
	"properties": map[string]interface{}{
		"confirm": map[string]interface{}{"type": "boolean"},
	},
	"required": []string{"confirm"},
}

func TestRequire(t *testing.T) {
	t.Parallel()
	both := NewExchange(true, true, nil)
	formOnly := NewExchange(true, false, nil)

	tests := []struct {
		name        string
		ex          *Exchange
		reqs        []Request
		wantErr     string
		unsupported bool
	}{
		{name: "form", ex: both, reqs: []Request{Form("c", "Confirm?", confirmSchema)}},
		{name: "url", ex: both, reqs: []Request{URL("u", "Sign in", "https://example.com/auth")}},
		{name: "two requests", ex: both, reqs: []Request{
			Form("c", "Confirm?", confirmSchema),
			URL("u", "Sign in", "https://example.com/auth"),
		}},
		{name: "none", ex: both, wantErr: "no requests"},
		{name: "empty key", ex: both, reqs: []Request{Form("", "Confirm?", confirmSchema)}, wantErr: "key must not be empty"},
		{name: "empty message", ex: both, reqs: []Request{Form("c", " ", confirmSchema)}, wantErr: "message must not be empty"},
		{name: "no schema", ex: both, reqs: []Request{Form("c", "Confirm?", nil)}, wantErr: "needs a schema"},
		{name: "schema not object", ex: both, reqs: []Request{Form("c", "Confirm?", map[string]interface{}{"type": "string"})}, wantErr: "must be \"object\""},
		{name: "no url", ex: both, reqs: []Request{URL("u", "Sign in", "")}, wantErr: "needs a URL"},
		{name: "unknown mode", ex: both, reqs: []Request{{Key: "x", Mode: "telepathy", Message: "Hm"}}, wantErr: "unknown mode"},
		{name: "duplicate key", ex: both, reqs: []Request{
			Form("c", "Confirm?", confirmSchema),
			Form("c", "Again?", confirmSchema),
		}, wantErr: "duplicate"},
		{name: "url unsupported", ex: formOnly, reqs: []Request{URL("u", "Sign in", "https://example.com/auth")}, unsupported: true},
		{name: "no exchange", ex: nil, reqs: []Request{Form("c", "Confirm?", confirmSchema)}, unsupported: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			if tt.ex != nil {
				ctx = NewContext(ctx, tt.ex)
			}
			err := Require(ctx, tt.reqs...)
			ire, isIRE := AsInputRequired(err)
			switch {
			case tt.unsupported:
				if !errors.Is(err, ErrUnsupported) {
					t.Fatalf("Require error = %v, want ErrUnsupported", err)
				}
			case tt.wantErr != "":
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("Require error = %v, want one containing %q", err, tt.wantErr)
				}
				if isIRE {
					t.Fatal("a malformed request produced an InputRequiredError")
				}
			default:
				if !isIRE {
					t.Fatalf("Require error = %v, want an InputRequiredError", err)
				}
				if len(ire.Requests) != len(tt.reqs) {
					t.Errorf("got %d requests, want %d", len(ire.Requests), len(tt.reqs))
				}
			}
		})
	}
}

func TestAsInputRequired_Wrapped(t *testing.T) {
	t.Parallel()
	ctx := NewContext(context.Background(), NewExchange(true, false, nil))
	err := fmt.Errorf("wrapped: %w", Require(ctx, Form("c", "Confirm?", confirmSchema)))
	if _, ok := AsInputRequired(err); !ok {
		t.Error("AsInputRequired did not see through wrapping")
	}
	if _, ok := AsInputRequired(errors.New("other")); ok {
		t.Error("AsInputRequired matched an unrelated error")
	}
}

func TestExchange_NilSafe(t *testing.T) {
	t.Parallel()
	var e *Exchange
	if e.Supports(ModeForm) || e.Supports(ModeURL) {
		t.Error("nil Exchange claims support")
	}
	if _, ok := e.Response("c"); ok {
		t.Error("nil Exchange returned a response")
	}
	if len(e.Responses()) != 0 {
		t.Error("nil Exchange returned responses")
	}
	if FromContext(context.Background()) != nil {
		t.Error("FromContext found an Exchange in an empty context")
	}
}

func TestExchange_Responses(t *testing.T) {
	t.Parallel()
	e := NewExchange(true, false, map[string]Response{
		"c": {Action: ActionAccept, Content: map[string]interface{}{
			"confirm": true, "name": "Test User", "count": float64(3),
		}},
		"d": {Action: ActionDecline},
	})
	r, ok := e.Response("c")
	if !ok || !r.Accepted() {
		t.Fatalf("Response(c) = %+v, %v", r, ok)
	}
	if v, ok := r.Bool("confirm"); !ok || !v {
		t.Errorf("Bool(confirm) = %v, %v", v, ok)
	}
	if v, ok := r.String("name"); !ok || v != "Test User" {
		t.Errorf("String(name) = %q, %v", v, ok)
	}
	if v, ok := r.Number("count"); !ok || v != 3 {
		t.Errorf("Number(count) = %v, %v", v, ok)
	}
	if _, ok := r.Bool("name"); ok {
		t.Error("Bool accepted a string field")
	}
	if d, _ := e.Response("d"); d.Accepted() {
		t.Error("a declined response reports Accepted")
	}

	copied := e.Responses()
	delete(copied, "c")
	if _, ok := e.Response("c"); !ok {
		t.Error("Responses returned the Exchange's own map")
	}
}

func TestRequestParams(t *testing.T) {
	t.Parallel()
	form := Form("c", "Confirm?", confirmSchema).Params()
	if form["mode"] != "form" || form["message"] != "Confirm?" || form["requestedSchema"] == nil {
		t.Errorf("form params = %v", form)
	}
	if _, ok := form["url"]; ok {
		t.Error("form params carry a url")
	}
	url := URL("u", "Sign in", "https://example.com/auth").Params()
	if url["mode"] != "url" || url["url"] != "https://example.com/auth" {
		t.Errorf("url params = %v", url)
	}
	if _, ok := url["requestedSchema"]; ok {
		t.Error("url params carry a requestedSchema")
	}
	if _, ok := url["elicitationId"]; ok {
		t.Error("2026-07-28 url params carry an elicitationId")
	}
}
