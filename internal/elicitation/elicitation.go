/*-------------------------------------------------------------------------
 *
 * pgEdge Natural Language Agent
 *
 * Copyright (c) 2025 - 2026, pgEdge, Inc.
 * This software is released under The PostgreSQL License
 *
 *-------------------------------------------------------------------------
 */

// Package elicitation lets a tool handler ask the user, rather than the
// model, for input before it continues: a confirmation, a typed value, or
// a visit to a URL.
//
// A handler gets the call's Exchange with FromContext, checks which modes
// the client supports with Supports, reads any answers already given with
// Response, and returns the error from Require when it still needs input.
// The MCP server turns that error into whatever the client's protocol
// revision uses:
//
//   - for a 2026-07-28 client, an input_required result carrying
//     inputRequests and a signed requestState (Multi Round-Trip Requests);
//     the client asks the user and retries the call with inputResponses;
//   - for a 2025-11-25 client on stdio that declared elicitation.url at
//     initialize, a URLElicitationRequiredError (-32042), for URL mode
//     only.
//
// Responses are only ever returned for a retry whose requestState the
// server signed for the same principal, tool and arguments within the
// last ten minutes, so a confirmation cannot be replayed by another user
// or reused for different arguments.
//
// When the client cannot elicit, Supports returns false and the handler
// must decide for itself what to do, saying so in its result. There is
// deliberately no argument the model could pass instead.
package elicitation

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// Mode is an elicitation mode.
type Mode string

const (
	// ModeForm collects structured, non-sensitive data in the client.
	ModeForm Mode = "form"

	// ModeURL sends the user to a URL for an interaction that must not
	// pass through the client, such as a sign-in.
	ModeURL Mode = "url"
)

// Action values a client returns for an elicitation.
const (
	ActionAccept  = "accept"
	ActionDecline = "decline"
	ActionCancel  = "cancel"
)

// Request is one question for the user. Build it with Form or URL.
type Request struct {
	// Key identifies the request within the call; the client's answer
	// comes back under the same key.
	Key string

	// Mode is ModeForm or ModeURL.
	Mode Mode

	// Message explains to the user why their input is needed.
	Message string

	// Schema is the form's requestedSchema (form mode only): an object
	// schema whose properties are primitive types, without nesting.
	Schema map[string]interface{}

	// URL is the page the user should open (URL mode only).
	URL string

	// ElicitationID identifies a URL mode elicitation to a 2025-11-25
	// client; one is generated when empty. It is not used for
	// 2026-07-28 clients, whose URL mode has no identifier.
	ElicitationID string
}

// Form builds a form mode request. schema is the requestedSchema object,
// for example:
//
//	map[string]interface{}{
//	    "type": "object",
//	    "properties": map[string]interface{}{
//	        "confirm": map[string]interface{}{"type": "boolean"},
//	    },
//	    "required": []string{"confirm"},
//	}
func Form(key, message string, schema map[string]interface{}) Request {
	return Request{Key: key, Mode: ModeForm, Message: message, Schema: schema}
}

// URL builds a URL mode request.
func URL(key, message, url string) Request {
	return Request{Key: key, Mode: ModeURL, Message: message, URL: url}
}

// Response is the client's answer to one Request.
type Response struct {
	// Action is ActionAccept, ActionDecline or ActionCancel.
	Action string `json:"action"`

	// Content holds the submitted form values when Action is
	// ActionAccept in form mode. The client fills it in from what the
	// user typed, so treat it as untrusted input and validate it.
	Content map[string]interface{} `json:"content,omitempty"`
}

// Accepted reports whether the user accepted.
func (r Response) Accepted() bool {
	return r.Action == ActionAccept
}

// String returns a string field of Content.
func (r Response) String(field string) (string, bool) {
	v, ok := r.Content[field].(string)
	return v, ok
}

// Bool returns a boolean field of Content.
func (r Response) Bool(field string) (bool, bool) {
	v, ok := r.Content[field].(bool)
	return v, ok
}

// Number returns a numeric field of Content.
func (r Response) Number(field string) (float64, bool) {
	v, ok := r.Content[field].(float64)
	return v, ok
}

// Exchange describes what elicitation the current tool call can use and
// holds any verified answers it already carries. A nil *Exchange is valid
// and supports nothing.
type Exchange struct {
	form      bool
	url       bool
	responses map[string]Response
}

// NewExchange returns an Exchange for a call whose client supports the
// given modes and which carries the given verified responses. Only the
// MCP server, which checks the client's capabilities and verifies the
// responses, should call it; tests may use it to drive a handler.
func NewExchange(form, url bool, responses map[string]Response) *Exchange {
	return &Exchange{form: form, url: url, responses: responses}
}

// Supports reports whether the client can be asked for input in mode.
func (e *Exchange) Supports(mode Mode) bool {
	if e == nil {
		return false
	}
	switch mode {
	case ModeForm:
		return e.form
	case ModeURL:
		return e.url
	default:
		return false
	}
}

// Response returns the verified answer to the request with key, if the
// call carries one.
func (e *Exchange) Response(key string) (Response, bool) {
	if e == nil {
		return Response{}, false
	}
	r, ok := e.responses[key]
	return r, ok
}

// Responses returns a copy of every verified answer the call carries.
func (e *Exchange) Responses() map[string]Response {
	out := map[string]Response{}
	if e == nil {
		return out
	}
	for k, v := range e.responses {
		out[k] = v
	}
	return out
}

type contextKey struct{}

// NewContext returns ctx carrying e.
func NewContext(ctx context.Context, e *Exchange) context.Context {
	return context.WithValue(ctx, contextKey{}, e)
}

// FromContext returns the Exchange in ctx, or nil (which supports
// nothing) when there is none, as on a call that did not come through the
// MCP server.
func FromContext(ctx context.Context) *Exchange {
	if ctx == nil {
		return nil
	}
	e, _ := ctx.Value(contextKey{}).(*Exchange)
	return e
}

// InputRequiredError is returned by Require. A tool handler returns it
// unchanged as its error, and the MCP server turns it into the client's
// form of "ask the user, then retry".
type InputRequiredError struct {
	Requests []Request
}

func (e *InputRequiredError) Error() string {
	keys := make([]string, len(e.Requests))
	for i, r := range e.Requests {
		keys[i] = r.Key
	}
	return "user input required: " + strings.Join(keys, ", ")
}

// AsInputRequired reports whether err is, or wraps, an InputRequiredError.
func AsInputRequired(err error) (*InputRequiredError, bool) {
	var ire *InputRequiredError
	if errors.As(err, &ire) {
		return ire, true
	}
	return nil, false
}

// ErrUnsupported is wrapped by Require's error when the client cannot be
// asked in one of the requested modes. A handler should check Supports
// first, so this indicates a bug in the handler.
var ErrUnsupported = errors.New("elicitation mode not supported by the client")

// Require returns an *InputRequiredError asking the user for reqs, for
// the handler to return as its error. It returns a plain error instead if
// a request is malformed or uses a mode the client does not support.
func Require(ctx context.Context, reqs ...Request) error {
	if len(reqs) == 0 {
		return errors.New("elicitation: no requests given")
	}
	e := FromContext(ctx)
	seen := make(map[string]bool, len(reqs))
	for _, r := range reqs {
		if err := r.validate(); err != nil {
			return err
		}
		if seen[r.Key] {
			return fmt.Errorf("elicitation: duplicate request key %q", r.Key)
		}
		seen[r.Key] = true
		if !e.Supports(r.Mode) {
			return fmt.Errorf("elicitation: %q: %w: %s", r.Key, ErrUnsupported, r.Mode)
		}
	}
	return &InputRequiredError{Requests: append([]Request(nil), reqs...)}
}

func (r Request) validate() error {
	if r.Key == "" {
		return errors.New("elicitation: request key must not be empty")
	}
	if strings.TrimSpace(r.Message) == "" {
		return fmt.Errorf("elicitation: %q: message must not be empty", r.Key)
	}
	switch r.Mode {
	case ModeForm:
		if r.Schema == nil {
			return fmt.Errorf("elicitation: %q: form mode needs a schema", r.Key)
		}
		if t, _ := r.Schema["type"].(string); t != "object" {
			return fmt.Errorf("elicitation: %q: schema type must be \"object\"", r.Key)
		}
	case ModeURL:
		if r.URL == "" {
			return fmt.Errorf("elicitation: %q: URL mode needs a URL", r.Key)
		}
	default:
		return fmt.Errorf("elicitation: %q: unknown mode %q", r.Key, r.Mode)
	}
	return nil
}

// Params returns the elicitation/create params object for r, as sent to
// a 2026-07-28 client inside inputRequests.
func (r Request) Params() map[string]interface{} {
	p := map[string]interface{}{
		"mode":    string(r.Mode),
		"message": r.Message,
	}
	switch r.Mode {
	case ModeForm:
		p["requestedSchema"] = r.Schema
	case ModeURL:
		p["url"] = r.URL
	}
	return p
}
