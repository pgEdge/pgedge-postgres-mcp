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
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"

	"pgedge-postgres-mcp/internal/auth"
	"pgedge-postgres-mcp/internal/elicitation"
)

// Elicitation glue between the transports and internal/elicitation.
//
// Before a tools/call reaches its tool, beginElicitation works out which
// elicitation modes the client supports and verifies any requestState
// and inputResponses the call carries; the result travels to the tool
// handler in its context. If the handler returns an
// elicitation.InputRequiredError, finishElicitation turns it into the
// client's form of "ask the user, then retry":
//
//   - A modern (2026-07-28) request declares its capabilities in _meta on
//     every call. Form mode needs the requestState signing key, which
//     comes from secret_file, because answers are only trusted when they
//     arrive with a requestState this server signed for the same
//     principal, tool and arguments; without the key only URL mode, which
//     carries no answers the server relies on, is offered.
//   - A legacy (handshake-era) request gets URL mode only, through a
//     -32042 URLElicitationRequiredError, and only on stdio when the
//     client negotiated 2025-11-25 (the revision that added URL mode) and
//     declared elicitation.url at initialize. Form mode would need a
//     server-to-client elicitation/create request, which this server does
//     not send. The HTTP transport keeps no session, so it cannot know
//     what a legacy client declared at initialize, and offers nothing.

// urlElicitationMinVersion is the first handshake-era revision with URL
// mode elicitation and the -32042 error.
const urlElicitationMinVersion = "2025-11-25"

// stdioPrincipal is the principal for every stdio call; the transport has
// a single, local user.
const stdioPrincipal = "stdio"

// SetElicitationSigner enables form mode elicitation for modern clients,
// using signer to protect requestState. With no signer, a modern client
// gets URL mode only.
func (s *Server) SetElicitationSigner(signer *elicitation.Signer) {
	s.elicitSigner = signer
}

// elicitationCall is the elicitation state of one tools/call.
type elicitationCall struct {
	modern   bool
	form     bool
	url      bool
	binding  elicitation.Binding
	answers  map[string]elicitation.Response
	exchange *elicitation.Exchange
}

// elicitationModes reads the elicitation capability from a client
// capabilities object. An empty elicitation object means form mode only,
// for compatibility with clients written before URL mode existed.
func elicitationModes(caps map[string]interface{}) (form, url bool) {
	e, ok := caps["elicitation"].(map[string]interface{})
	if !ok {
		return false, false
	}
	if len(e) == 0 {
		return true, false
	}
	_, form = e["form"]
	_, url = e["url"]
	return form, url
}

// principalFromContext identifies the authenticated caller of an HTTP
// request: the user for a user or OAuth login, otherwise the API token.
// With authentication off every caller is the same principal.
func principalFromContext(ctx context.Context) string {
	if username := auth.GetUsernameFromContext(ctx); username != "" {
		return "user:" + username
	}
	if tokenHash := auth.GetTokenHashFromContext(ctx); tokenHash != "" {
		return "token:" + tokenHash
	}
	return "anonymous"
}

// beginElicitation prepares the elicitation state of a tools/call. meta
// is the request's _meta for a modern request and nil for a legacy one;
// legacyURL says whether a legacy client may be sent a -32042 error. A
// non-nil RPCError means the call must be rejected: its requestState or
// inputResponses could not be trusted or parsed.
func (s *Server) beginElicitation(principal string, params ToolCallParams, meta *RequestMeta, legacyURL bool) (*elicitationCall, *RPCError) {
	call := &elicitationCall{
		binding: elicitation.Binding{
			Principal: principal,
			Tool:      params.Name,
			Arguments: params.Arguments,
		},
		answers: map[string]elicitation.Response{},
	}

	if meta == nil {
		call.url = legacyURL
		call.exchange = elicitation.NewExchange(false, call.url, nil)
		return call, nil
	}

	call.modern = true
	call.form, call.url = elicitationModes(meta.ClientCapabilities)
	if s.elicitSigner == nil {
		call.form = false
	}

	if params.RequestState != "" {
		if rpcErr := s.readAnswers(call, params); rpcErr != nil {
			return nil, rpcErr
		}
	}

	call.exchange = elicitation.NewExchange(call.form, call.url, call.answers)
	return call, nil
}

// readAnswers verifies a retry's requestState and collects into call the
// answers it carries from earlier rounds and those in inputResponses.
func (s *Server) readAnswers(call *elicitationCall, params ToolCallParams) *RPCError {
	if s.elicitSigner == nil {
		return &RPCError{Code: -32602, Message: "Invalid params",
			Data: "requestState was not issued by this server"}
	}
	asked, carried, err := s.elicitSigner.Verify(params.RequestState, call.binding)
	if err != nil {
		return &RPCError{Code: -32602, Message: "Invalid params", Data: err.Error()}
	}
	for k, v := range carried {
		call.answers[k] = v
	}
	// Only answers to the questions this state says were asked are read;
	// anything else in inputResponses is ignored, as the spec directs for
	// information the server did not ask for.
	for _, key := range asked {
		raw, ok := params.InputResponses[key]
		if !ok {
			continue
		}
		resp, err := parseElicitResult(raw)
		if err != nil {
			return &RPCError{Code: -32602, Message: "Invalid params",
				Data: fmt.Sprintf("inputResponses[%q]: %v", key, err)}
		}
		call.answers[key] = resp
	}
	return nil
}

// parseElicitResult decodes one ElicitResult from inputResponses. Content
// is kept only when the user accepted, since it means nothing otherwise.
func parseElicitResult(raw json.RawMessage) (elicitation.Response, error) {
	var resp elicitation.Response
	if err := json.Unmarshal(raw, &resp); err != nil {
		return elicitation.Response{}, fmt.Errorf("not a valid ElicitResult: %w", err)
	}
	switch resp.Action {
	case elicitation.ActionAccept:
	case elicitation.ActionDecline, elicitation.ActionCancel:
		resp.Content = nil
	default:
		return elicitation.Response{}, fmt.Errorf("unknown action %q", resp.Action)
	}
	return resp, nil
}

// finishElicitation turns a tool's InputRequiredError into the result
// (modern) or error (legacy) to send. Exactly one return value is
// non-nil.
func (s *Server) finishElicitation(call *elicitationCall, ire *elicitation.InputRequiredError) (interface{}, *RPCError) {
	if rpcErr := checkModes(call, ire); rpcErr != nil {
		return nil, rpcErr
	}
	if !call.modern {
		return nil, legacyURLError(ire)
	}
	return s.inputRequiredResult(call, ire)
}

// checkModes refuses a request in a mode the client lacks. Require
// already does so, but a handler could build the error itself, so check
// again rather than send the client something it never declared.
func checkModes(call *elicitationCall, ire *elicitation.InputRequiredError) *RPCError {
	for _, r := range ire.Requests {
		supported := (r.Mode == elicitation.ModeForm && call.form) ||
			(r.Mode == elicitation.ModeURL && call.url)
		if !supported {
			return &RPCError{Code: -32603, Message: "Internal error",
				Data: fmt.Sprintf("tool requested %s mode elicitation, which the client does not support", r.Mode)}
		}
	}
	return nil
}

// legacyURLError builds the 2025-11-25 -32042 error. checkModes has
// already made sure every request is in URL mode.
func legacyURLError(ire *elicitation.InputRequiredError) *RPCError {
	elicitations := make([]URLElicitation, 0, len(ire.Requests))
	for _, r := range ire.Requests {
		id := r.ElicitationID
		if id == "" {
			id = uuid.NewString()
		}
		elicitations = append(elicitations, URLElicitation{
			Mode:          string(elicitation.ModeURL),
			ElicitationID: id,
			URL:           r.URL,
			Message:       r.Message,
		})
	}
	return &RPCError{
		Code:    URLElicitationRequiredErrorCode,
		Message: "This request requires more information.",
		Data:    URLElicitationRequiredErrorData{Elicitations: elicitations},
	}
}

// inputRequiredResult builds the 2026-07-28 input_required result, with a
// signed requestState when the server has a signing key.
func (s *Server) inputRequiredResult(call *elicitationCall, ire *elicitation.InputRequiredError) (interface{}, *RPCError) {
	result := InputRequiredResult{
		ResultType:    ResultTypeInputRequired,
		InputRequests: make(map[string]InputRequest, len(ire.Requests)),
	}
	asked := make([]string, 0, len(ire.Requests))
	for _, r := range ire.Requests {
		result.InputRequests[r.Key] = InputRequest{
			Method: "elicitation/create",
			Params: r.Params(),
		}
		asked = append(asked, r.Key)
	}
	if s.elicitSigner == nil {
		return result, nil
	}

	// Carry the answers already given, less any question being asked
	// again, so the final retry presents every answer.
	carried := make(map[string]elicitation.Response, len(call.answers))
	for k, v := range call.answers {
		if _, again := result.InputRequests[k]; !again {
			carried[k] = v
		}
	}
	state, err := s.elicitSigner.Issue(call.binding, asked, carried)
	if err != nil {
		return nil, &RPCError{Code: -32603, Message: "Internal error", Data: err.Error()}
	}
	result.RequestState = state
	return result, nil
}
