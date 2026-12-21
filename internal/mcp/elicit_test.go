/*-------------------------------------------------------------------------
 *
 * pgEdge Natural Language Agent
 *
 * Copyright (c) 2025 - 2026, pgEdge, Inc.
 * This software is released under The PostgreSQL License
 *
 *-------------------------------------------------------------------------
 */

package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"pgedge-postgres-mcp/internal/auth"
	"pgedge-postgres-mcp/internal/elicitation"
)

var confirmSchema = map[string]interface{}{
	"type": "object",
	"properties": map[string]interface{}{
		"confirm": map[string]interface{}{"type": "boolean"},
	},
	"required": []string{"confirm"},
}

// confirmingTools is a tool provider whose tool asks for a form
// confirmation, then for a URL mode sign-in, and completes once both have
// been answered, reporting what it was told.
func confirmingTools() *mockToolProvider {
	return &mockToolProvider{
		executeFunc: func(ctx context.Context, name string, args map[string]interface{}) (ToolResponse, error) {
			ex := elicitation.FromContext(ctx)
			confirm, ok := ex.Response("confirm")
			if !ok {
				return ToolResponse{}, elicitation.Require(ctx,
					elicitation.Form("confirm", "Drop the table?", confirmSchema))
			}
			if !confirm.Accepted() {
				return NewToolSuccess("declined")
			}
			if ex.Supports(elicitation.ModeURL) {
				if _, ok := ex.Response("signin"); !ok {
					return ToolResponse{}, elicitation.Require(ctx,
						elicitation.URL("signin", "Sign in", "https://example.com/auth"))
				}
			}
			v, _ := confirm.Bool("confirm")
			if v {
				return NewToolSuccess("confirmed")
			}
			return NewToolSuccess("not confirmed")
		},
	}
}

// urlTools asks only for a URL mode interaction.
func urlTools() *mockToolProvider {
	return &mockToolProvider{
		executeFunc: func(ctx context.Context, name string, args map[string]interface{}) (ToolResponse, error) {
			return ToolResponse{}, elicitation.Require(ctx,
				elicitation.URL("signin", "Sign in", "https://example.com/auth"))
		},
	}
}

func testSigner(t *testing.T) *elicitation.Signer {
	t.Helper()
	s, err := elicitation.NewSigner(bytes.Repeat([]byte{7}, 32))
	if err != nil {
		t.Fatalf("NewSigner: %v", err)
	}
	return s
}

// callModernHTTP sends a modern tools/call through the full HTTP request
// handler, as the user named in ctx, and returns the decoded response.
func callModernHTTP(t *testing.T, server *Server, ctx context.Context, caps map[string]interface{}, extra map[string]interface{}) JSONRPCResponse {
	t.Helper()
	params := map[string]interface{}{
		"name":      "drop_table",
		"arguments": map[string]interface{}{"table": "t1"},
		"_meta": map[string]interface{}{
			"io.modelcontextprotocol/protocolVersion":    "2026-07-28",
			"io.modelcontextprotocol/clientCapabilities": caps,
		},
	}
	for k, v := range extra {
		params[k] = v
	}
	body, err := json.Marshal(map[string]interface{}{
		"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": params,
	})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "/mcp/v1", bytes.NewReader(body)).WithContext(ctx)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("MCP-Protocol-Version", "2026-07-28")
	req.Header.Set("Mcp-Method", "tools/call")
	req.Header.Set("Mcp-Name", "drop_table")
	w := httptest.NewRecorder()
	server.handleHTTPRequest(w, req)

	var resp JSONRPCResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response %q: %v", w.Body.String(), err)
	}
	return resp
}

func resultMap(t *testing.T, resp JSONRPCResponse) map[string]interface{} {
	t.Helper()
	if resp.Error != nil {
		t.Fatalf("unexpected error: %+v", resp.Error)
	}
	m, ok := resp.Result.(map[string]interface{})
	if !ok {
		t.Fatalf("result is %T, want an object", resp.Result)
	}
	return m
}

func resultText(t *testing.T, resp JSONRPCResponse) string {
	t.Helper()
	m := resultMap(t, resp)
	if m["resultType"] != "complete" {
		t.Fatalf("resultType = %v, want complete; result %v", m["resultType"], m)
	}
	content, _ := m["content"].([]interface{})
	if len(content) == 0 {
		t.Fatalf("no content in %v", m)
	}
	text, _ := content[0].(map[string]interface{})["text"].(string)
	return text
}

var bothModes = map[string]interface{}{
	"elicitation": map[string]interface{}{"form": map[string]interface{}{}, "url": map[string]interface{}{}},
}

func userCtx(name string) context.Context {
	return context.WithValue(context.Background(), auth.UsernameContextKey, name)
}

func TestElicitationModes(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		caps      map[string]interface{}
		form, url bool
	}{
		{name: "none", caps: map[string]interface{}{}},
		{name: "empty object means form", caps: map[string]interface{}{"elicitation": map[string]interface{}{}}, form: true},
		{name: "form", caps: map[string]interface{}{"elicitation": map[string]interface{}{"form": map[string]interface{}{}}}, form: true},
		{name: "url", caps: map[string]interface{}{"elicitation": map[string]interface{}{"url": map[string]interface{}{}}}, url: true},
		{name: "both", caps: bothModes, form: true, url: true},
		{name: "not an object", caps: map[string]interface{}{"elicitation": true}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			form, url := elicitationModes(tt.caps)
			if form != tt.form || url != tt.url {
				t.Errorf("elicitationModes = %v, %v; want %v, %v", form, url, tt.form, tt.url)
			}
		})
	}
}

func TestPrincipalFromContext(t *testing.T) {
	t.Parallel()
	tokenCtx := context.WithValue(context.Background(), auth.TokenHashContextKey, "abc")
	both := context.WithValue(userCtx("test"), auth.TokenHashContextKey, "abc")
	for ctx, want := range map[context.Context]string{
		context.Background(): "anonymous",
		userCtx("test"):      "user:test",
		tokenCtx:             "token:abc",
		both:                 "user:test",
	} {
		if got := principalFromContext(ctx); got != want {
			t.Errorf("principalFromContext = %q, want %q", got, want)
		}
	}
}

// TestModernHTTP_MultiRoundTrip drives a tool through a form round and a
// URL round, checking that the answer from the first round reaches the
// tool on the final retry via the signed requestState.
func TestModernHTTP_MultiRoundTrip(t *testing.T) {
	t.Parallel()
	server := NewServer(confirmingTools())
	server.SetElicitationSigner(testSigner(t))
	ctx := userCtx("test")

	// Round 1: the tool asks for a form confirmation.
	r1 := resultMap(t, callModernHTTP(t, server, ctx, bothModes, nil))
	if r1["resultType"] != "input_required" {
		t.Fatalf("resultType = %v, want input_required", r1["resultType"])
	}
	reqs, _ := r1["inputRequests"].(map[string]interface{})
	confirm, _ := reqs["confirm"].(map[string]interface{})
	if confirm["method"] != "elicitation/create" {
		t.Fatalf("inputRequests = %v", reqs)
	}
	params, _ := confirm["params"].(map[string]interface{})
	if params["mode"] != "form" || params["requestedSchema"] == nil {
		t.Errorf("form params = %v", params)
	}
	state1, _ := r1["requestState"].(string)
	if state1 == "" {
		t.Fatal("no requestState")
	}
	if _, ok := r1["_meta"].(map[string]interface{})["io.modelcontextprotocol/serverInfo"]; !ok {
		t.Error("input_required result lacks the modern _meta")
	}

	// Round 2: answer it; the tool now wants a URL interaction.
	r2 := resultMap(t, callModernHTTP(t, server, ctx, bothModes, map[string]interface{}{
		"requestState": state1,
		"inputResponses": map[string]interface{}{
			"confirm": map[string]interface{}{"action": "accept", "content": map[string]interface{}{"confirm": true}},
			// Not asked for this round, so ignored.
			"signin": map[string]interface{}{"action": "accept"},
		},
	}))
	if r2["resultType"] != "input_required" {
		t.Fatalf("round 2 resultType = %v, want input_required", r2["resultType"])
	}
	reqs2, _ := r2["inputRequests"].(map[string]interface{})
	signin, _ := reqs2["signin"].(map[string]interface{})
	sp, _ := signin["params"].(map[string]interface{})
	if sp["mode"] != "url" || sp["url"] != "https://example.com/auth" {
		t.Fatalf("round 2 inputRequests = %v", reqs2)
	}
	if _, ok := sp["elicitationId"]; ok {
		t.Error("2026-07-28 URL request carries an elicitationId")
	}
	state2, _ := r2["requestState"].(string)

	// Round 3: answer the URL request with only its own response; the
	// confirmation comes from the carried state.
	r3 := callModernHTTP(t, server, ctx, bothModes, map[string]interface{}{
		"requestState":   state2,
		"inputResponses": map[string]interface{}{"signin": map[string]interface{}{"action": "accept"}},
	})
	if got := resultText(t, r3); got != "confirmed" {
		t.Errorf("tool result = %q, want confirmed", got)
	}
}

func TestModernHTTP_Declined(t *testing.T) {
	t.Parallel()
	server := NewServer(confirmingTools())
	server.SetElicitationSigner(testSigner(t))
	ctx := userCtx("test")
	r1 := resultMap(t, callModernHTTP(t, server, ctx, bothModes, nil))
	r2 := callModernHTTP(t, server, ctx, bothModes, map[string]interface{}{
		"requestState": r1["requestState"],
		"inputResponses": map[string]interface{}{
			"confirm": map[string]interface{}{"action": "decline", "content": map[string]interface{}{"confirm": true}},
		},
	})
	if got := resultText(t, r2); got != "declined" {
		t.Errorf("tool result = %q, want declined", got)
	}
}

func TestModernHTTP_RejectsBadRetries(t *testing.T) {
	t.Parallel()
	signer := testSigner(t)
	server := NewServer(confirmingTools())
	server.SetElicitationSigner(signer)
	r1 := resultMap(t, callModernHTTP(t, server, userCtx("test"), bothModes, nil))
	state := r1["requestState"].(string)

	accept := map[string]interface{}{
		"confirm": map[string]interface{}{"action": "accept", "content": map[string]interface{}{"confirm": true}},
	}
	tests := []struct {
		name   string
		server *Server
		ctx    context.Context
		extra  map[string]interface{}
	}{
		{name: "other user", server: server, ctx: userCtx("other"),
			extra: map[string]interface{}{"requestState": state, "inputResponses": accept}},
		{name: "forged state", server: server, ctx: userCtx("test"),
			extra: map[string]interface{}{"requestState": state + "x", "inputResponses": accept}},
		{name: "unknown action", server: server, ctx: userCtx("test"),
			extra: map[string]interface{}{"requestState": state, "inputResponses": map[string]interface{}{
				"confirm": map[string]interface{}{"action": "maybe"}}}},
		{name: "state without a signer", server: NewServer(confirmingTools()), ctx: userCtx("test"),
			extra: map[string]interface{}{"requestState": state, "inputResponses": accept}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			resp := callModernHTTP(t, tt.server, tt.ctx, bothModes, tt.extra)
			if resp.Error == nil || resp.Error.Code != -32602 {
				t.Fatalf("response = %+v, want a -32602 error", resp)
			}
		})
	}
}

// TestModernHTTP_ResponsesWithoutStateIgnored checks that answers sent
// without a requestState are never trusted: the tool asks again.
func TestModernHTTP_ResponsesWithoutStateIgnored(t *testing.T) {
	t.Parallel()
	server := NewServer(confirmingTools())
	server.SetElicitationSigner(testSigner(t))
	r := resultMap(t, callModernHTTP(t, server, userCtx("test"), bothModes, map[string]interface{}{
		"inputResponses": map[string]interface{}{
			"confirm": map[string]interface{}{"action": "accept", "content": map[string]interface{}{"confirm": true}},
		},
	}))
	if r["resultType"] != "input_required" {
		t.Fatalf("resultType = %v, want input_required", r["resultType"])
	}
}

// TestModernHTTP_Unavailable checks the cases where the tool cannot ask:
// the client did not declare the mode, or form mode has no signing key.
// The handler's Require error then reaches the client as a tool error.
func TestModernHTTP_Unavailable(t *testing.T) {
	t.Parallel()
	withSigner := NewServer(confirmingTools())
	withSigner.SetElicitationSigner(testSigner(t))
	tests := []struct {
		name   string
		server *Server
		caps   map[string]interface{}
	}{
		{name: "no capability", server: withSigner, caps: map[string]interface{}{}},
		{name: "url only", server: withSigner, caps: map[string]interface{}{
			"elicitation": map[string]interface{}{"url": map[string]interface{}{}}}},
		{name: "no signer", server: NewServer(confirmingTools()), caps: bothModes},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			resp := callModernHTTP(t, tt.server, userCtx("test"), tt.caps, nil)
			if resp.Error == nil || !strings.Contains(resp.Error.Message+toString(resp.Error.Data), "not supported") {
				t.Fatalf("response = %+v, want an unsupported-mode error", resp)
			}
		})
	}
}

func toString(v interface{}) string {
	s, _ := v.(string)
	return s
}

// TestModernHTTP_URLWithoutSigner checks that URL mode works without the
// secret file, with no requestState issued.
func TestModernHTTP_URLWithoutSigner(t *testing.T) {
	t.Parallel()
	server := NewServer(urlTools())
	r := resultMap(t, callModernHTTP(t, server, userCtx("test"), bothModes, nil))
	if r["resultType"] != "input_required" {
		t.Fatalf("resultType = %v, want input_required", r["resultType"])
	}
	if _, ok := r["requestState"]; ok {
		t.Error("requestState issued without a signer")
	}
}

// TestLegacyHTTP_NoElicitation checks that a legacy HTTP call never gets
// a -32042 error, since the transport cannot know what the client
// declared at initialize.
func TestLegacyHTTP_NoElicitation(t *testing.T) {
	t.Parallel()
	server := NewServer(urlTools())
	resp := server.handleRequestHTTP(userCtx("test"), JSONRPCRequest{
		JSONRPC: "2.0", ID: 1, Method: "tools/call",
		Params: map[string]interface{}{"name": "drop_table", "arguments": map[string]interface{}{}},
	})
	if resp.Error == nil || resp.Error.Code == URLElicitationRequiredErrorCode {
		t.Fatalf("response = %+v, want an ordinary tool error", resp)
	}
}

func stdioCall(t *testing.T, server *Server, method string, params map[string]interface{}) JSONRPCResponse {
	t.Helper()
	out := captureStdout(t, func() {
		server.handleRequest(JSONRPCRequest{JSONRPC: "2.0", ID: float64(1), Method: method, Params: params})
	})
	var resp JSONRPCResponse
	if err := json.Unmarshal([]byte(out), &resp); err != nil {
		t.Fatalf("decode response %q: %v", out, err)
	}
	return resp
}

// TestLegacyStdio_URLElicitation covers the -32042 path: only a client
// that negotiated 2025-11-25 and declared elicitation.url gets it.
// captureStdout replaces os.Stdout, so these subtests run serially.
func TestLegacyStdio_URLElicitation(t *testing.T) {
	tests := []struct {
		name    string
		version string
		caps    map[string]interface{}
		want42  bool
	}{
		{name: "url declared", version: "2025-11-25", caps: map[string]interface{}{
			"elicitation": map[string]interface{}{"url": map[string]interface{}{}}}, want42: true},
		{name: "form only", version: "2025-11-25", caps: map[string]interface{}{
			"elicitation": map[string]interface{}{}}},
		{name: "older revision", version: "2025-06-18", caps: map[string]interface{}{
			"elicitation": map[string]interface{}{"url": map[string]interface{}{}}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := NewServer(urlTools())
			init := stdioCall(t, server, "initialize", map[string]interface{}{
				"protocolVersion": tt.version,
				"capabilities":    tt.caps,
				"clientInfo":      map[string]interface{}{"name": "test-client", "version": "1.0.0"},
			})
			if init.Error != nil {
				t.Fatalf("initialize: %+v", init.Error)
			}
			resp := stdioCall(t, server, "tools/call", map[string]interface{}{
				"name": "drop_table", "arguments": map[string]interface{}{},
			})
			if resp.Error == nil {
				t.Fatalf("response = %+v, want an error", resp)
			}
			if got := resp.Error.Code == URLElicitationRequiredErrorCode; got != tt.want42 {
				t.Fatalf("error = %+v, want -32042: %v", resp.Error, tt.want42)
			}
			if !tt.want42 {
				return
			}
			data, _ := resp.Error.Data.(map[string]interface{})
			list, _ := data["elicitations"].([]interface{})
			if len(list) != 1 {
				t.Fatalf("elicitations = %v", data)
			}
			e := list[0].(map[string]interface{})
			if e["mode"] != "url" || e["url"] != "https://example.com/auth" || e["elicitationId"] == "" || e["message"] != "Sign in" {
				t.Errorf("elicitation = %v", e)
			}
		})
	}
}

// TestModernStdio_FormRoundTrip checks the stdio transport binds state to
// its fixed principal and wraps the result as a modern one.
func TestModernStdio_FormRoundTrip(t *testing.T) {
	server := NewServer(confirmingTools())
	server.SetElicitationSigner(testSigner(t))
	meta := map[string]interface{}{
		"io.modelcontextprotocol/protocolVersion": "2026-07-28",
		"io.modelcontextprotocol/clientCapabilities": map[string]interface{}{
			"elicitation": map[string]interface{}{},
		},
	}
	r1 := resultMap(t, stdioCall(t, server, "tools/call", map[string]interface{}{
		"name": "drop_table", "arguments": map[string]interface{}{"table": "t1"}, "_meta": meta,
	}))
	if r1["resultType"] != "input_required" {
		t.Fatalf("resultType = %v, want input_required", r1["resultType"])
	}
	r2 := stdioCall(t, server, "tools/call", map[string]interface{}{
		"name": "drop_table", "arguments": map[string]interface{}{"table": "t1"}, "_meta": meta,
		"requestState": r1["requestState"],
		"inputResponses": map[string]interface{}{
			"confirm": map[string]interface{}{"action": "accept", "content": map[string]interface{}{"confirm": false}},
		},
	})
	if got := resultText(t, r2); got != "not confirmed" {
		t.Errorf("tool result = %q, want not confirmed", got)
	}
}
