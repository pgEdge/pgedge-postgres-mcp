/*-------------------------------------------------------------------------
 *
 * pgEdge Natural Language Agent
 *
 * Copyright (c) 2025 - 2026, pgEdge, Inc.
 * This software is released under The PostgreSQL License
 *
 *-------------------------------------------------------------------------
 */

package chat

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"sort"
	"strings"
	"time"

	"pgedge-postgres-mcp/internal/mcp"
	"pgedge-postgres-mcp/internal/redact"

	"github.com/chzyer/readline"
	llmlib "github.com/pgEdge/pgedge-go-llm-lib/llm"
	"github.com/pgEdge/pgedge-go-llm-lib/llm/provider/anthropic"
	_ "github.com/pgEdge/pgedge-go-llm-lib/llm/provider/gemini"
	_ "github.com/pgEdge/pgedge-go-llm-lib/llm/provider/ollama"
	_ "github.com/pgEdge/pgedge-go-llm-lib/llm/provider/openai"
)

// chatLLM is the slice of llmlib.Client that the chat package
// actually uses. Both the real library client and the test mocks
// satisfy this small interface — defining it locally keeps the chat
// package decoupled from the rest of the library surface (Embed,
// Rerank, ChatStream, etc.) without re-introducing a wrapper layer.
type chatLLM interface {
	Chat(ctx context.Context, req llmlib.ChatRequest) (*llmlib.ChatResponse, error)
	ListModels(ctx context.Context, opts ...llmlib.ListModelsOption) ([]string, error)
}

// Client is the main chat client
type Client struct {
	config                *Config
	ui                    *UI
	mcp                   MCPClient
	llm                   chatLLM
	libTools              []llmlib.Tool
	messages              []llmlib.Message
	tools                 []mcp.Tool
	resources             []mcp.Resource
	prompts               []mcp.Prompt
	preferences           *Preferences
	conversations         *ConversationsClient
	oauth                 *OAuthClient
	currentConversationID string
	currentDBWritable     bool
}

// NewClient creates a new chat client
func NewClient(cfg *Config, overrides *ConfigOverrides) (*Client, error) {
	// Load user preferences
	prefs, err := LoadPreferences()
	if err != nil {
		// Log error but don't fail - use defaults
		fmt.Fprintf(os.Stderr, "Warning: Failed to load preferences: %v\n", err)
		prefs = getDefaultPreferences()
	}

	// Apply UI preferences from saved prefs
	cfg.UI.DisplayStatusMessages = prefs.UI.DisplayStatusMessages
	cfg.UI.RenderMarkdown = prefs.UI.RenderMarkdown
	cfg.UI.Debug = prefs.UI.Debug
	// Color preference (inverted: Color=true means NoColor=false)
	// Only apply if not already set by environment variable NO_COLOR
	if os.Getenv("NO_COLOR") == "" {
		cfg.UI.NoColor = !prefs.UI.Color
	}

	// === PROVIDER SELECTION LOGIC ===
	// Priority: flags > saved provider (if configured) > first configured provider
	if !overrides.ProviderSet {
		// Check if saved provider is configured
		if prefs.LastProvider != "" && cfg.IsProviderConfigured(prefs.LastProvider) {
			cfg.LLM.Provider = prefs.LastProvider
		} else {
			// Use first configured provider (anthropic > openai > gemini > ollama)
			configuredProviders := cfg.GetConfiguredProviders()
			if len(configuredProviders) == 0 {
				return nil, fmt.Errorf("no LLM provider configured (set API key for anthropic, openai or gemini, or an ollama URL)")
			}
			cfg.LLM.Provider = configuredProviders[0]
		}
	}

	// Update prefs with actual provider being used
	prefs.LastProvider = cfg.LLM.Provider

	// === MODEL SELECTION ===
	// If model not set via flag, clear it so initializeLLM() will auto-select
	// based on saved preferences and available models from the provider
	if !overrides.ModelSet {
		cfg.LLM.Model = ""
	}

	ui := NewUI(cfg.UI.NoColor, cfg.UI.RenderMarkdown)
	ui.DisplayStatusMessages = cfg.UI.DisplayStatusMessages
	return &Client{
		config:      cfg,
		ui:          ui,
		messages:    []llmlib.Message{},
		preferences: prefs,
	}, nil
}

// sanitizeTerminal ensures the terminal is in a sane state.
// This fixes issues if a previous run exited without restoring terminal settings
// (e.g., if the program crashed while in raw mode).
func (c *Client) sanitizeTerminal() {
	// Use stty sane to reset terminal to a sensible state
	// This is a no-op if terminal is already in a good state
	cmd := exec.Command("stty", "sane")
	cmd.Stdin = os.Stdin
	_ = cmd.Run() //nolint:errcheck // Best-effort terminal reset, errors are expected on non-TTY
}

// Run starts the chat client
func (c *Client) Run(ctx context.Context) error {
	// Ensure terminal is in a sane state at startup
	// This fixes issues if a previous run exited without restoring terminal settings
	c.sanitizeTerminal()

	// Connect to MCP server
	if err := c.connectToMCP(ctx); err != nil {
		return fmt.Errorf("failed to connect to MCP server: %w", err)
	}
	defer c.mcp.Close()

	// Initialize MCP connection
	if err := c.mcp.Initialize(ctx); err != nil {
		return fmt.Errorf("failed to initialize MCP connection: %w", err)
	}

	// Get available tools
	tools, err := c.mcp.ListTools(ctx)
	if err != nil {
		return fmt.Errorf("failed to list tools: %w", err)
	}
	c.setTools(tools)

	// Get available resources
	resources, err := c.mcp.ListResources(ctx)
	if err != nil {
		// Don't fail if resources are not supported by the server
		// Just log the error and continue
		if c.config.UI.Debug {
			fmt.Fprintf(os.Stderr, "Warning: Failed to list resources: %v\n", err)
		}
		c.resources = []mcp.Resource{}
	} else {
		c.resources = resources
	}

	// Get available prompts
	prompts, err := c.mcp.ListPrompts(ctx)
	if err != nil {
		// Don't fail if prompts are not supported by the server
		// Just log the error and continue
		if c.config.UI.Debug {
			fmt.Fprintf(os.Stderr, "Warning: Failed to list prompts: %v\n", err)
		}
		c.prompts = []mcp.Prompt{}
	} else {
		c.prompts = prompts
	}

	// Restore saved database preference for this server
	c.restoreDatabasePreference(ctx)

	// Initialize LLM client
	if err := c.initializeLLM(); err != nil {
		return fmt.Errorf("failed to initialize LLM: %w", err)
	}

	// Print welcome message with version info
	serverName, serverVersion := c.mcp.GetServerInfo()
	c.ui.PrintWelcome(ClientVersion, serverVersion)
	c.ui.PrintSystemMessage(fmt.Sprintf("Connected to %s (%d tools, %d resources, %d prompts)", serverName, len(c.tools), len(c.resources), len(c.prompts)))
	c.ui.PrintSystemMessage(fmt.Sprintf("Using LLM: %s (%s)", c.config.LLM.Provider, c.config.LLM.Model))

	// Display current database with write mode status
	if databases, current, err := c.mcp.ListDatabases(ctx); err == nil && len(databases) > 0 {
		mode := "read-only"
		writable := false
		for _, db := range databases {
			if db.Name == current && db.AllowWrites {
				mode = "read/write"
				writable = true
				break
			}
		}
		c.currentDBWritable = writable
		c.ui.PrintSystemMessage(fmt.Sprintf("Database: %s (%s)", current, mode))
		if writable {
			c.ui.PrintSystemMessage("WARNING: This database has write access enabled. The AI can execute INSERT, UPDATE, DELETE, and other data-modifying queries.")
		}
	}

	c.ui.PrintSeparator()

	// Start chat loop
	return c.chatLoop(ctx)
}

// connectToMCP establishes connection to the MCP server
func (c *Client) connectToMCP(ctx context.Context) error {
	if c.config.MCP.Mode == "http" {
		// HTTP mode. The URL is normalised up front so every auth mode
		// (and the OAuth discovery request, which needs the origin
		// without /mcp/v1) can rely on it.
		url := c.config.MCP.URL
		if !strings.HasPrefix(url, "http://") && !strings.HasPrefix(url, "https://") {
			if c.config.MCP.TLS {
				url = "https://" + url
			} else {
				url = "http://" + url
			}
		}
		if !strings.HasSuffix(url, "/mcp/v1") {
			if strings.HasSuffix(url, "/") {
				url += "mcp/v1"
			} else {
				url += "/mcp/v1"
			}
		}

		var tokenSource TokenSource

		switch c.config.MCP.AuthMode {
		case "auto", "oauth":
			origin := strings.TrimSuffix(url, "/mcp/v1")
			// Discovery happens before anything has been printed, so a
			// server that accepts the connection and then never answers
			// would otherwise hang the CLI at startup with no output
			// and no way to tell what it was waiting for. The same
			// deadline bounds it as every other request this client
			// makes.
			discoveryCtx, cancelDiscovery := context.WithTimeout(ctx, oauthDiscoveryTimeout)
			meta, err := DiscoverOAuth(discoveryCtx, http.DefaultClient, origin)
			cancelDiscovery()
			switch {
			case err == nil:
				oc := c.newOAuthClient(origin, meta)
				if err := oc.Login(ctx); err != nil {
					return fmt.Errorf("OAuth login failed: %w", err)
				}
				c.oauth = oc
				tokenSource = oc.Token
				if subject := oc.Subject(); subject != "" {
					c.ui.PrintSystemMessage(fmt.Sprintf("Authenticated via OAuth as %s", subject))
				}
			case c.config.MCP.AuthMode == "auto":
				// Discovery did not produce a metadata document this
				// client will act on, whether because the server has no
				// OAuth, because it answered the well-known path with an
				// error, or because the request never got there. In auto
				// mode every one of those means the same thing: use the
				// authentication that worked before OAuth existed.
				if !errors.Is(err, ErrNoOAuth) {
					c.ui.PrintSystemMessage(fmt.Sprintf("OAuth discovery failed (%v); falling back to the configured authentication", err))
				}
				ts, err := c.legacyTokenSource(ctx)
				if err != nil {
					return err
				}
				tokenSource = ts
			default:
				return fmt.Errorf("OAuth discovery failed: %w", err)
			}
		case "none":
			// No authentication - connect without a token. Used when the
			// server has auth disabled.
			tokenSource = func() string { return "" }
		case "user":
			ts, err := c.userAuthTokenSource(ctx)
			if err != nil {
				return err
			}
			tokenSource = ts
		default:
			// Token authentication mode (the only remaining case is "token").
			token := c.config.MCP.Token
			if token == "" {
				token = c.ui.PromptForToken()
				if token == "" {
					return fmt.Errorf("authentication token is required for HTTP mode")
				}
			}
			tokenSource = func() string { return token }
		}

		c.mcp = NewHTTPClientWithSource(url, tokenSource)
		// Initialize conversations client for HTTP mode with authentication
		c.conversations = NewConversationsClientWithSource(url, tokenSource)
	} else {
		// Stdio mode
		mcpClient, err := NewStdioClient(c.config.MCP.ServerPath, c.config.MCP.ServerConfigPath)
		if err != nil {
			return err
		}
		c.mcp = mcpClient
	}

	return nil
}

// newOAuthClient builds the OAuthClient used to authenticate against the
// server at origin, whose metadata has already been discovered as meta.
func (c *Client) newOAuthClient(origin string, meta *oauthMetadata) *OAuthClient {
	oc := &OAuthClient{
		BaseURL:   origin,
		HTTP:      &http.Client{},
		NoBrowser: c.config.MCP.NoBrowser,
		Prompt:    c.ui.PrintSystemMessage,
	}
	oc.meta = meta
	return oc
}

// legacyTokenSource resolves the token source auth-mode "auto" falls back
// to when the server does not advertise OAuth: a configured static token,
// or interactive username/password authentication.
func (c *Client) legacyTokenSource(ctx context.Context) (TokenSource, error) {
	if c.config.MCP.Token != "" {
		token := c.config.MCP.Token
		return func() string { return token }, nil
	}
	return c.userAuthTokenSource(ctx)
}

// userAuthTokenSource prompts for (or uses configured) credentials,
// authenticates against the server, and returns a TokenSource fixed to
// the resulting session token.
func (c *Client) userAuthTokenSource(ctx context.Context) (TokenSource, error) {
	username := c.config.MCP.Username
	password := c.config.MCP.Password

	// Prompt for username if not provided
	if username == "" {
		var err error
		username, err = c.ui.PromptForUsername(ctx)
		if err != nil {
			// User interrupted (Ctrl+C) or other input error
			return nil, fmt.Errorf("authentication canceled")
		}
		if username == "" {
			return nil, fmt.Errorf("username is required for user authentication")
		}
	}

	// Prompt for password if not provided
	if password == "" {
		var err error
		password, err = c.ui.PromptForPassword(ctx)
		if err != nil {
			// User interrupted (Ctrl+C) or other input error
			return nil, fmt.Errorf("authentication canceled")
		}
		if password == "" {
			return nil, fmt.Errorf("password is required for user authentication")
		}
	}

	// Authenticate and get session token
	sessionToken, err := c.authenticateUser(ctx, username, password)
	if err != nil {
		return nil, fmt.Errorf("authentication failed: %w", err)
	}
	return func() string { return sessionToken }, nil
}

// authenticateUser authenticates with username/password and returns a session token
func (c *Client) authenticateUser(ctx context.Context, username, password string) (string, error) {
	// Construct the URL for authentication (without /mcp/v1 suffix)
	baseURL := c.config.MCP.URL
	if !strings.HasPrefix(baseURL, "http://") && !strings.HasPrefix(baseURL, "https://") {
		if c.config.MCP.TLS {
			baseURL = "https://" + baseURL
		} else {
			baseURL = "http://" + baseURL
		}
	}

	// Ensure URL ends with /mcp/v1
	if !strings.HasSuffix(baseURL, "/mcp/v1") {
		if strings.HasSuffix(baseURL, "/") {
			baseURL += "mcp/v1"
		} else {
			baseURL += "/mcp/v1"
		}
	}

	// Create a temporary HTTP client without authentication to call authenticate_user
	tempClient := NewHTTPClient(baseURL, "")

	// Call authenticate_user tool
	args := map[string]interface{}{
		"username": username,
		"password": password,
	}

	response, err := tempClient.CallTool(ctx, "authenticate_user", args)
	if err != nil {
		return "", err
	}

	// Check for errors in response
	if response.IsError {
		if len(response.Content) > 0 {
			return "", fmt.Errorf("%v", response.Content[0].Text)
		}
		return "", fmt.Errorf("authentication failed")
	}

	// Parse the response to extract session token
	if len(response.Content) == 0 {
		return "", fmt.Errorf("empty response from authentication")
	}

	// The response is JSON: {"success": true, "session_token": "...", "expires_at": "...", "message": "..."}
	var authResult struct {
		Success      bool   `json:"success"`
		SessionToken string `json:"session_token"`
		ExpiresAt    string `json:"expires_at"`
		Message      string `json:"message"`
	}

	// Parse JSON from text content
	if err := json.Unmarshal([]byte(response.Content[0].Text), &authResult); err != nil {
		return "", fmt.Errorf("failed to parse authentication response: %w", err)
	}

	if !authResult.Success || authResult.SessionToken == "" {
		return "", fmt.Errorf("authentication failed: %s", authResult.Message)
	}

	return authResult.SessionToken, nil
}

// setTools updates the MCP tool list cache and the pre-converted
// library tool slice used in chat requests.
func (c *Client) setTools(tools []mcp.Tool) {
	c.tools = tools
	c.libTools = mcpToolsToLibTools(tools)
}

// writeConfirmationSubject decides whether a tool call must be confirmed by
// the user before it runs, and returns the text to show them. It is only
// consulted when the current database permits writes.
//
// For query_database the statement itself is classified, so an ordinary read
// on a write-enabled connection is not interrupted. Every other tool is judged
// by the readOnlyHint the server advertises. That covers operator-defined
// custom tools, which can write too and were previously never confirmed
// because this check was keyed to a single tool name.
//
// A tool that advertises no annotation at all is not confirmed, which keeps
// the built-in read-only tools quiet. Any new tool capable of writing must
// therefore advertise readOnlyHint false to be caught here. A tool that is not
// read-only but explicitly advertises destructiveHint false, such as
// select_database_connection, only changes session state and is not
// confirmed either.
func (c *Client) writeConfirmationSubject(name string, input map[string]interface{}) (string, bool) {
	if name == "query_database" {
		queryStr, ok := input["query"].(string)
		if !ok {
			return "", false
		}
		if _, isWrite := ClassifyQuery(queryStr); !isWrite {
			return "", false
		}
		return queryStr, true
	}

	if !c.toolMayWrite(name) {
		return "", false
	}
	return describeToolCall(name, input), true
}

// toolMayWrite reports whether the named tool advertises that it can modify
// data in the database. It needs an explicit readOnlyHint of false, and a
// destructiveHint that is not explicitly false; an absent destructiveHint
// counts as possibly destructive, as the MCP specification defaults it to
// true. An absent readOnlyHint is treated as read-only.
//
// Here destructiveHint false must mean that the tool writes no data, as with
// select_database_connection, which only changes session state. The MCP
// specification also allows it for purely additive writes, so a tool that
// inserts rows must not set it, or it will run without confirmation.
func (c *Client) toolMayWrite(name string) bool {
	for _, t := range c.tools {
		if t.Name != name {
			continue
		}
		a := t.Annotations
		if a == nil || a.ReadOnlyHint == nil || *a.ReadOnlyHint {
			return false
		}
		return a.DestructiveHint == nil || *a.DestructiveHint
	}
	return false
}

// describeToolCall renders a tool call for the confirmation prompt, since
// there is no single statement to show for a tool that is not query_database.
func describeToolCall(name string, input map[string]interface{}) string {
	if len(input) == 0 {
		return fmt.Sprintf("%s()", name)
	}
	args, err := json.MarshalIndent(input, "", "  ")
	if err != nil {
		return fmt.Sprintf("%s(...)", name)
	}
	return fmt.Sprintf("%s with arguments:\n%s", name, args)
}

// mcpToolsToLibTools converts the MCP tool descriptors into the
// library's tool form used in llmlib.ChatRequest. The MCP InputSchema
// is round-tripped through JSON because llmlib.Tool.InputSchema is a
// json.RawMessage.
func mcpToolsToLibTools(tools []mcp.Tool) []llmlib.Tool {
	if len(tools) == 0 {
		return nil
	}
	out := make([]llmlib.Tool, 0, len(tools))
	for _, t := range tools {
		raw, err := json.Marshal(t.InputSchema)
		if err != nil {
			// Should never happen for a well-formed InputSchema;
			// fall back to an empty object.
			raw = []byte(`{}`)
		}
		out = append(out, llmlib.Tool{
			Name:        t.Name,
			Description: t.Description,
			InputSchema: raw,
		})
	}
	return out
}

// newLLMClient builds an llmlib.Client from the chat config for the
// given provider and model. When debug is true the client's HTTP
// traffic is logged via newTracingHTTPClient.
func (c *Client) newLLMClient(provider, model string, debug bool) (llmlib.Client, error) {
	opts := llmlib.Options{
		Model:     model,
		MaxTokens: llmlib.Int(c.config.LLM.MaxTokens),
	}
	switch provider {
	case "anthropic":
		opts.APIKey = c.config.LLM.AnthropicAPIKey
		opts.BaseURL = c.config.LLM.AnthropicBaseURL
	case "openai":
		opts.APIKey = c.config.LLM.OpenAIAPIKey
		opts.BaseURL = c.config.LLM.OpenAIBaseURL
	case "gemini":
		opts.APIKey = c.config.LLM.GeminiAPIKey
		opts.BaseURL = c.config.LLM.GeminiBaseURL
	case "ollama":
		// Ollama has no API key. Empty BaseURL keeps the library
		// default (http://localhost:11434).
		opts.BaseURL = c.config.LLM.OllamaURL
	default:
		return nil, fmt.Errorf("unsupported LLM provider: %s", provider)
	}
	if debug {
		opts.HTTPClient = newTracingHTTPClient(provider, model)
	}
	return llmlib.NewClient(provider, opts)
}

// initializeLLM creates the LLM client with model validation and auto-selection
func (c *Client) initializeLLM() error {
	provider := c.config.LLM.Provider

	// Validate provider up-front so unsupported values surface a clear
	// error before any client construction is attempted.
	switch provider {
	case "anthropic", "openai", "gemini", "ollama":
		// ok
	default:
		return fmt.Errorf("unsupported LLM provider: %s", provider)
	}

	// Create a temporary client (no model selected yet) to query the
	// provider's available models.
	tempClient, err := c.newLLMClient(provider, "", false)
	if err != nil {
		return fmt.Errorf("failed to create %s client: %w", provider, err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// Restrict the list to chat-capable models up front. The library
	// backs this with real per-model data (e.g. Ollama's /api/show)
	// rather than a name guess, and filtering here means every
	// selection tier below — saved preference, family match, provider
	// default, and the final fallback — only ever sees chat-capable
	// models, not just the last of them.
	availableModels, err := tempClient.ListModels(ctx, llmlib.WithCapabilities(llmlib.ModelCapabilityChat))
	if err != nil {
		if c.config.UI.Debug {
			fmt.Fprintf(os.Stderr, "Warning: Failed to list models from %s: %s\n", provider, redact.Error(err))
		}
		availableModels = nil
	}

	// If the provider answered but nothing on the list looks chat-capable
	// (e.g. an Ollama instance with only an embedding model pulled),
	// fetch the same list again without the filter. selectModel's final
	// fallback uses this to name a model the provider actually offers
	// rather than reaching for an unvalidated hardcoded default — the
	// same guarantee it gave before the list was filtered by capability.
	// Skipped when the first call already failed outright: a second,
	// unfiltered request to an unreachable provider would only add
	// latency to an already-failing path.
	var rawModels []string
	if err == nil && len(availableModels) == 0 {
		if raw, rawErr := tempClient.ListModels(ctx); rawErr == nil {
			rawModels = raw
		}
	}

	// Select the best model to use
	selection := c.selectModel(provider, availableModels, rawModels)
	c.config.LLM.Model = selection.model

	if selection.usedFamilyMatch && c.config.UI.Debug {
		savedModel := c.preferences.GetModelForProvider(provider)
		fmt.Fprintf(os.Stderr, "[DEBUG] Model updated: %s → %s (newer version available)\n",
			savedModel, selection.model)
	}

	shouldSave := !selection.hadSavedPref || selection.usedFamilyMatch
	if shouldSave {
		c.preferences.SetModelForProvider(provider, selection.model)
		if err := SavePreferences(c.preferences); err != nil {
			if c.config.UI.Debug {
				fmt.Fprintf(os.Stderr, "Warning: Failed to save preferences: %v\n", err)
			}
		}
	}

	// Build the production client with the selected model and the
	// configured debug flag (which controls tracing).
	client, err := c.newLLMClient(provider, c.config.LLM.Model, c.config.UI.Debug)
	if err != nil {
		return fmt.Errorf("failed to create %s client: %w", provider, err)
	}
	c.llm = client
	return nil
}

// PrefixCompleter implements readline.AutoCompleter for prefix-based history
type PrefixCompleter struct {
}

// Do implements the AutoCompleter interface for prefix-based history completion
func (pc *PrefixCompleter) Do(line []rune, pos int) (newLine [][]rune, length int) {
	// Get current line text
	lineStr := string(line[:pos])

	// If line is empty, don't suggest anything
	if lineStr == "" {
		return nil, 0
	}

	// This is called for Tab completion - we don't want to interfere with that
	// We only want to filter history on up/down arrows, which readline handles differently
	return nil, 0
}

// chatLoop runs the interactive chat loop
func (c *Client) chatLoop(ctx context.Context) error {
	// Use history file from config
	historyFile := c.config.HistoryFile

	// Configure readline with custom prompt
	rl, err := readline.NewEx(&readline.Config{
		Prompt:                 c.ui.GetPrompt(),
		HistoryFile:            historyFile,
		HistoryLimit:           1000,
		DisableAutoSaveHistory: false,
		InterruptPrompt:        "^C",
		EOFPrompt:              "^D",
		HistorySearchFold:      true, // Enable case-insensitive history search
		// Unfortunately, chzyer/readline doesn't support prefix-based history filtering
		// on up/down arrows natively. Users can use Ctrl+R for reverse search.
	})
	if err != nil {
		return fmt.Errorf("failed to initialize readline: %w", err)
	}
	defer rl.Close()

	// Monitor context cancellation in a goroutine
	go func() {
		<-ctx.Done()
		rl.Close() // Closing readline will cause Readline() to return an error
	}()

	// Main readline loop
	for {
		// This blocks until user provides input
		line, err := rl.Readline()

		if err != nil {
			// Handle various exit conditions
			if err == readline.ErrInterrupt || err == io.EOF {
				fmt.Println()
				c.ui.PrintSystemMessage("Goodbye!")
				return nil
			}
			// Check if context was canceled
			if ctx.Err() != nil {
				fmt.Println()
				c.ui.PrintSystemMessage("Goodbye!")
				return nil
			}
			return fmt.Errorf("readline error: %w", err)
		}

		userInput := strings.TrimSpace(line)
		if userInput == "" {
			continue
		}

		// Check for slash commands (all CLI commands start with /)
		if cmd := ParseSlashCommand(userInput); cmd != nil {
			// /paste needs the readline instance, so it is handled here
			// rather than in HandleSlashCommand.
			if cmd.Command == "paste" {
				c.handlePaste(ctx, rl)
				continue
			}
			if c.HandleSlashCommand(ctx, cmd) {
				continue // Command was handled
			}
			// Unknown slash command - inform user
			c.ui.PrintError(fmt.Sprintf("Unknown command: /%s (type /help for available commands)", cmd.Command))
			continue
		}

		// Everything else goes to the LLM
		if err := c.processQuery(ctx, userInput); err != nil {
			c.ui.PrintError(err.Error())
		}

		c.ui.PrintSeparator()
		// Readline will automatically display the prompt on the next iteration
	}
}

// lineReader is the part of readline.Instance that collectPastedInput uses,
// kept as an interface so that the collection logic can be tested without a
// terminal.
type lineReader interface {
	Readline() (string, error)
}

// collectPastedInput reads lines until Ctrl+D (reported by readline as
// io.EOF) and returns them joined with newlines, with leading and trailing
// blank lines removed. Ctrl+C (readline.ErrInterrupt) discards everything
// read so far and returns aborted=true. Lines are taken verbatim, including
// their indentation, so a pasted line that happens to start with '/' is
// content, not a command.
func collectPastedInput(r lineReader) (text string, aborted bool, err error) {
	var lines []string
	for {
		line, err := r.Readline()
		switch {
		case err == nil:
			lines = append(lines, line)
		case errors.Is(err, io.EOF):
			return strings.Join(trimBlankLines(lines), "\n"), false, nil
		case errors.Is(err, readline.ErrInterrupt):
			return "", true, nil
		default:
			return "", false, err
		}
	}
}

// trimBlankLines drops leading and trailing lines that contain only
// whitespace, leaving every other line, and its whitespace, untouched.
func trimBlankLines(lines []string) []string {
	start, end := 0, len(lines)
	for start < end && strings.TrimSpace(lines[start]) == "" {
		start++
	}
	for end > start && strings.TrimSpace(lines[end-1]) == "" {
		end--
	}
	return lines[start:end]
}

// handlePaste implements the /paste command: it switches to a continuation
// prompt, collects lines until Ctrl+D, and sends the result to the LLM as a
// single query. Pasted lines are kept out of the readline history, since the
// history file is line-based and the fragments would be useless there.
func (c *Client) handlePaste(ctx context.Context, rl *readline.Instance) {
	c.ui.PrintSystemMessage("Paste your text; Ctrl+D on an empty line sends it, Ctrl+C cancels.")

	rl.HistoryDisable()
	rl.SetPrompt(c.ui.GetContinuationPrompt())
	text, aborted, err := collectPastedInput(rl)
	rl.SetPrompt(c.ui.GetPrompt())
	rl.HistoryEnable()

	switch {
	case err != nil:
		c.ui.PrintError(fmt.Sprintf("Failed to read pasted input: %v", err))
		return
	case aborted:
		c.ui.PrintSystemMessage("Paste cancelled.")
		return
	case text == "":
		c.ui.PrintSystemMessage("Nothing to send.")
		return
	}

	if err := c.processQuery(ctx, text); err != nil {
		c.ui.PrintError(err.Error())
	}
	c.ui.PrintSeparator()
}

// getBriefDescription extracts the first line or sentence from a description
func getBriefDescription(desc string) string {
	// Split by newlines and take first non-empty line
	lines := strings.Split(desc, "\n")
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line != "" {
			// If line ends with period, return it
			if strings.HasSuffix(line, ".") {
				return line
			}
			// Otherwise, find first sentence (period followed by space or end)
			if idx := strings.Index(line, ". "); idx != -1 {
				return line[:idx+1]
			}
			// No period found, return the whole line
			return line
		}
	}
	return desc
}

// CompactionRequest represents a request to compact chat history.
type CompactionRequest struct {
	Messages     []llmlib.Message `json:"messages"`
	MaxTokens    int              `json:"max_tokens,omitempty"`
	RecentWindow int              `json:"recent_window,omitempty"`
	KeepAnchors  bool             `json:"keep_anchors"`
}

// CompactionResponse contains the compacted messages and statistics.
type CompactionResponse struct {
	Messages       []llmlib.Message `json:"messages"`
	TokenEstimate  int              `json:"token_estimate"`
	CompactionInfo CompactionInfo   `json:"compaction_info"`
}

// CompactionInfo provides statistics about the compaction operation.
type CompactionInfo struct {
	OriginalCount    int     `json:"original_count"`
	CompactedCount   int     `json:"compacted_count"`
	DroppedCount     int     `json:"dropped_count"`
	TokensSaved      int     `json:"tokens_saved"`
	CompressionRatio float64 `json:"compression_ratio"`
}

// estimateTokens estimates the number of tokens in a string.
// Uses a rough heuristic of ~3.5 characters per token.
func estimateTokens(text string) int {
	if text == "" {
		return 0
	}
	// Rough heuristic: ~4 characters per token for English, ~3 for code/JSON
	// Use 3.5 as a middle ground to be conservative
	return (len(text) + 2) / 3 // Rounds up, slightly more conservative than /3.5
}

// estimateTotalTokens estimates the total tokens in a message array.
func estimateTotalTokens(messages []llmlib.Message) int {
	total := 0
	for _, msg := range messages {
		for _, block := range msg.Content {
			switch block.Type {
			case llmlib.BlockText:
				total += estimateTokens(block.Text)
			case llmlib.BlockToolUse:
				if block.ToolUse != nil {
					total += estimateTokens(string(block.ToolUse.Input))
				}
			case llmlib.BlockToolResult:
				total += estimateTokens(block.Text)
			}
		}
		// Add overhead for message structure (~10 tokens per message)
		total += 10
	}
	return total
}

// compactMessages reduces the message history to prevent token overflow.
// It tries to use the server-side smart compaction if available in HTTP mode,
// falling back to local basic compaction if needed.
func (c *Client) compactMessages(messages []llmlib.Message) []llmlib.Message {
	const maxRecentMessages = 10
	const maxTokens = 100000
	// Compact if estimated tokens exceed this threshold.
	// Note: Anthropic rate limits are typically 30k-60k input tokens/minute cumulative.
	// Setting lower allows multiple requests within the rate limit window.
	const tokenCompactionThreshold = 15000

	const minMessagesForCompaction = 15 // Don't compact unless we have at least 15 messages
	const minSavingsThreshold = 5       // Only compact if we can save at least 5 messages

	// Estimate total tokens in the conversation
	estimatedTokens := estimateTotalTokens(messages)

	// Check if we should compact based on token count OR message count
	shouldCompactByTokens := estimatedTokens > tokenCompactionThreshold
	shouldCompactByMessages := len(messages) >= minMessagesForCompaction

	// If neither threshold is met, skip compaction
	if !shouldCompactByTokens && !shouldCompactByMessages {
		return messages
	}

	// Log why we're compacting (for debugging)
	if c.config.UI.Debug {
		if shouldCompactByTokens {
			fmt.Fprintf(os.Stderr, "[DEBUG] Compaction triggered by token count: ~%d tokens (threshold: %d)\n",
				estimatedTokens, tokenCompactionThreshold)
		} else {
			fmt.Fprintf(os.Stderr, "[DEBUG] Compaction triggered by message count: %d messages (threshold: %d)\n",
				len(messages), minMessagesForCompaction)
		}
	}

	// Estimate if compaction would be worthwhile (only for message-based trigger)
	// With recentWindow=10 and keepAnchors=true, we keep at least: 1 (first) + 10 (recent) = 11
	// So we need at least 11 + minSavingsThreshold messages to make it worthwhile
	// For token-based trigger, always proceed since we need to reduce tokens
	if !shouldCompactByTokens && len(messages) < (11+minSavingsThreshold) {
		return messages
	}

	// Try server-side smart compaction if in HTTP mode
	if compacted, ok := c.tryServerCompaction(messages, maxTokens, maxRecentMessages, minSavingsThreshold); ok {
		return compacted
	}

	// Fall back to local basic compaction
	localCompacted := c.localCompactMessages(messages, maxRecentMessages)
	messagesSaved := len(messages) - len(localCompacted)

	// Only use local compaction if it actually saves enough messages
	if messagesSaved < minSavingsThreshold {
		if c.config.UI.Debug {
			fmt.Fprintf(os.Stderr, "[DEBUG] Local compaction skipped - only saved %d messages (threshold: %d)\n",
				messagesSaved, minSavingsThreshold)
		}
		return messages
	}

	return localCompacted
}

// tryServerCompaction attempts to use the server's smart compaction endpoint.
func (c *Client) tryServerCompaction(messages []llmlib.Message, maxTokens, recentWindow, minSavingsThreshold int) ([]llmlib.Message, bool) {
	// Only available in HTTP mode
	httpClient, ok := c.mcp.(*httpClient)
	if !ok {
		return nil, false
	}

	// Build compaction request
	reqBody := CompactionRequest{
		Messages:     messages,
		MaxTokens:    maxTokens,
		RecentWindow: recentWindow,
		KeepAnchors:  true,
	}

	jsonData, err := json.Marshal(reqBody)
	if err != nil {
		if c.config.UI.Debug {
			fmt.Fprintf(os.Stderr, "[DEBUG] Failed to marshal compaction request: %v\n", err)
		}
		return nil, false
	}

	// Call the compaction endpoint
	req, err := http.NewRequest("POST", httpClient.url+"/api/chat/compact", bytes.NewBuffer(jsonData))
	if err != nil {
		if c.config.UI.Debug {
			fmt.Fprintf(os.Stderr, "[DEBUG] Failed to create compaction request: %v\n", err)
		}
		return nil, false
	}

	req.Header.Set("Content-Type", "application/json")
	if httpClient.tokenSource != nil {
		if token := httpClient.tokenSource(); token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
	}

	resp, err := httpClient.client.Do(req)
	if err != nil {
		if c.config.UI.Debug {
			fmt.Fprintf(os.Stderr, "[DEBUG] Compaction request failed: %v\n", err)
		}
		return nil, false
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		if c.config.UI.Debug {
			fmt.Fprintf(os.Stderr, "[DEBUG] Compaction returned status %d\n", resp.StatusCode)
		}
		return nil, false
	}

	// Parse response
	var compactResp CompactionResponse
	if err := json.NewDecoder(resp.Body).Decode(&compactResp); err != nil {
		if c.config.UI.Debug {
			fmt.Fprintf(os.Stderr, "[DEBUG] Failed to decode compaction response: %v\n", err)
		}
		return nil, false
	}

	// Check if compaction actually saved enough messages
	info := compactResp.CompactionInfo
	messagesSaved := info.OriginalCount - info.CompactedCount
	if messagesSaved < minSavingsThreshold {
		if c.config.UI.Debug {
			fmt.Fprintf(os.Stderr, "[DEBUG] Server compaction skipped - only saved %d messages (threshold: %d)\n",
				messagesSaved, minSavingsThreshold)
		}
		return nil, false
	}

	// Show compaction status to user (only when actually using it)
	fmt.Fprintf(os.Stderr, "Compacting chat history...\n")

	if c.config.UI.Debug {
		fmt.Fprintf(os.Stderr, "[DEBUG] Server compaction: %d -> %d messages (dropped %d, saved %d tokens, ratio %.2f)\n",
			info.OriginalCount, info.CompactedCount, info.DroppedCount,
			info.TokensSaved, info.CompressionRatio)
	}

	return compactResp.Messages, true
}

// localCompactMessages performs basic local compaction.
// Strategy: Keep the first user message and the last N messages.
// This preserves the original query context while maintaining recent conversation flow.
// IMPORTANT: Ensures tool_use/tool_result message pairs are kept together to avoid
// API errors from orphaned tool references.
func (c *Client) localCompactMessages(messages []llmlib.Message, maxRecentMessages int) []llmlib.Message {
	compacted := make([]llmlib.Message, 0, maxRecentMessages+1)

	// Keep the first user message (original query)
	if len(messages) > 0 && messages[0].Role == llmlib.RoleUser {
		compacted = append(compacted, messages[0])
	}

	// Keep the last N messages
	startIdx := len(messages) - maxRecentMessages
	if startIdx < 1 {
		startIdx = 1 // Skip first message since we already added it
	}

	// Ensure we don't break tool_use/tool_result pairs
	// If the first message we're keeping contains tool_results, we must also
	// keep the preceding assistant message that contains the tool_use blocks
	startIdx = c.adjustStartForToolPairs(messages, startIdx)

	compacted = append(compacted, messages[startIdx:]...)

	if c.config.UI.Debug {
		fmt.Fprintf(os.Stderr, "[DEBUG] Local compaction: %d -> %d (kept first + last %d)\n",
			len(messages), len(compacted), maxRecentMessages)
	}

	return compacted
}

// adjustStartForToolPairs adjusts the start index to ensure tool_use/tool_result
// message pairs are kept together. If the message at startIdx contains tool_results,
// we need to include the preceding assistant message with tool_use blocks.
func (c *Client) adjustStartForToolPairs(messages []llmlib.Message, startIdx int) int {
	if startIdx <= 1 || startIdx >= len(messages) {
		return startIdx
	}

	// Check if the message at startIdx contains tool_results. Library
	// tool-result messages always use RoleTool, but historically the
	// CLI emitted them with RoleUser (for compatibility with the old
	// Anthropic wire format). Accept both.
	msg := messages[startIdx]
	if msg.Role != llmlib.RoleUser && msg.Role != llmlib.RoleTool {
		return startIdx
	}

	if c.hasToolResults(msg) {
		// Include the preceding assistant message (which should have tool_use)
		if startIdx > 1 {
			startIdx--
		}
	}

	return startIdx
}

// hasToolResults checks if a message contains tool_result blocks.
func (c *Client) hasToolResults(msg llmlib.Message) bool {
	for _, b := range msg.Content {
		if b.Type == llmlib.BlockToolResult {
			return true
		}
	}
	return false
}

// extractTextFromContent concatenates all BlockText content in a
// message, ignoring tool_use, tool_result, image and document blocks.
// Used by the conversation replay path which only renders text.
func extractTextFromContent(blocks []llmlib.ContentBlock) string {
	var parts []string
	for _, b := range blocks {
		if b.Type == llmlib.BlockText && b.Text != "" {
			parts = append(parts, b.Text)
		}
	}
	return strings.Join(parts, "\n")
}

// toolResultText reduces an MCP tool response payload to a single
// string suitable for an llmlib.BlockToolResult Text field. Multiple
// content items are joined with newlines; non-text items are skipped.
func toolResultText(items []mcp.ContentItem) string {
	if len(items) == 0 {
		return ""
	}
	var parts []string
	for _, c := range items {
		if c.Text != "" {
			parts = append(parts, c.Text)
		}
	}
	return strings.Join(parts, "\n")
}

func (c *Client) processQuery(ctx context.Context, query string) error {
	const maxAgenticLoops = 50 // Maximum iterations to prevent infinite loops

	// Add user message to conversation history (skip if empty, used for prompts)
	if query != "" {
		c.messages = append(c.messages, llmlib.UserText(query))
	}

	// Create a cancellable context for this request
	// This allows the user to cancel with Escape key
	reqCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	// Start thinking animation
	thinkingDone := make(chan struct{})
	go c.ui.ShowThinking(reqCtx, thinkingDone)

	// Start listening for Escape key to cancel the request
	go ListenForEscape(ctx, thinkingDone, cancel)

	// Agentic loop (allow up to maxAgenticLoops iterations for complex queries)
	for iteration := 0; iteration < maxAgenticLoops; iteration++ {
		// Compact message history to prevent token overflow
		compactedMessages := c.compactMessages(c.messages)

		// Build chat request with the appropriate system prompt for
		// the active database's read/write status. Anthropic gets
		// both system and tool prompt-caching markers applied to the
		// request via the provider extension helpers.
		req := llmlib.ChatRequest{
			Messages:     compactedMessages,
			Tools:        c.libTools,
			SystemPrompt: buildSystemPrompt(!c.currentDBWritable),
		}
		if c.config.LLM.Provider == "anthropic" {
			req = anthropic.WithSystemCaching(req)
			if len(c.libTools) > 0 {
				req = anthropic.WithToolCaching(req)
			}
		}

		response, err := c.llm.Chat(reqCtx, req)
		if err != nil {
			close(thinkingDone)
			// Wait for ListenForEscape to restore terminal from raw mode
			time.Sleep(50 * time.Millisecond)
			// Check if this was a user cancellation (Escape key)
			if reqCtx.Err() == context.Canceled && ctx.Err() == nil {
				// User canceled with Escape - keep the query in history
				// but don't save the Escape keypress
				c.ui.PrintCanceled()
				return nil // Return without error to continue the chat loop
			}
			// The provider quotes the key it rejected in an authentication
			// failure, and this message may be redirected to a log file.
			return fmt.Errorf("LLM error: %w", redact.ErrorValue(err))
		}

		if c.config.UI.Debug {
			logDebugTokens(c.config.LLM.Provider, response.Usage)
		}

		// Check if LLM wants to use tools
		if response.StopReason == llmlib.StopReasonToolUse {
			// Extract tool uses
			var toolUses []llmlib.ToolUse
			for _, block := range response.Content {
				if block.Type == llmlib.BlockToolUse && block.ToolUse != nil {
					toolUses = append(toolUses, *block.ToolUse)
				}
			}

			// Add assistant's message to history
			c.messages = append(c.messages, llmlib.Message{
				Role:    llmlib.RoleAssistant,
				Content: response.Content,
			})

			// Execute all tool calls
			toolResultBlocks := []llmlib.ContentBlock{}
			for _, toolUse := range toolUses {
				close(thinkingDone)
				// Give the thinking animation goroutine time to clear the line
				time.Sleep(50 * time.Millisecond)

				// Decode tool input for execution and display. A malformed
				// input is a model error — fail the tool call rather than
				// invoking it with whatever happened to parse (or an empty
				// object), which can do real damage with query_database.
				input := map[string]interface{}{}
				if len(toolUse.Input) > 0 {
					if err := json.Unmarshal(toolUse.Input, &input); err != nil {
						close(thinkingDone)
						time.Sleep(50 * time.Millisecond)
						c.ui.PrintError(fmt.Sprintf("Tool %q rejected: failed to parse input: %v", toolUse.Name, err))
						toolResultBlocks = append(toolResultBlocks, llmlib.ToolResultBlock(
							toolUse.ID,
							fmt.Sprintf("Tool input failed to parse: %v. Do not retry; ask the user how to proceed.", err),
							true,
						))
						thinkingDone = make(chan struct{})
						go c.ui.ShowThinking(reqCtx, thinkingDone)
						go ListenForEscape(ctx, thinkingDone, cancel)
						continue
					}
				}
				c.ui.PrintToolExecution(toolUse.Name, input)
				thinkingDone = make(chan struct{})
				go c.ui.ShowThinking(reqCtx, thinkingDone)
				// Start new Escape listener for this tool execution
				go ListenForEscape(ctx, thinkingDone, cancel)

				// Check whether this call needs the user's confirmation
				if c.currentDBWritable {
					if subject, needsConfirmation := c.writeConfirmationSubject(toolUse.Name, input); needsConfirmation {
						close(thinkingDone)
						time.Sleep(50 * time.Millisecond)

						if !c.ui.PromptWriteConfirmation(subject) {
							toolResultBlocks = append(toolResultBlocks, llmlib.ToolResultBlock(
								toolUse.ID,
								"Execution was declined by the user. Do not retry this call. Ask the user how they would like to proceed.",
								true,
							))
							thinkingDone = make(chan struct{})
							go c.ui.ShowThinking(reqCtx, thinkingDone)
							go ListenForEscape(ctx, thinkingDone, cancel)
							continue
						}

						// Restart thinking animation after confirmation
						thinkingDone = make(chan struct{})
						go c.ui.ShowThinking(reqCtx, thinkingDone)
						go ListenForEscape(ctx, thinkingDone, cancel)
					}
				}

				result, err := c.mcp.CallTool(reqCtx, toolUse.Name, input)
				if err != nil {
					// Check if this was a user cancellation (Escape key)
					if reqCtx.Err() == context.Canceled && ctx.Err() == nil {
						close(thinkingDone)
						// User canceled with Escape - keep the query in history
						// but don't save the Escape keypress
						c.ui.PrintCanceled()
						return nil
					}
					toolResultBlocks = append(toolResultBlocks, llmlib.ToolResultBlock(
						toolUse.ID, fmt.Sprintf("Error: %v", err), true))
				} else {
					toolResultBlocks = append(toolResultBlocks, llmlib.ToolResultBlock(
						toolUse.ID, toolResultText(result.Content), result.IsError))

					// Refresh tool list after successful manage_connections operation
					// This ensures we get the updated tool list when database connection changes
					if toolUse.Name == "manage_connections" && !result.IsError {
						if newTools, err := c.mcp.ListTools(reqCtx); err == nil {
							c.setTools(newTools)
						}
					}

					// Notify user when LLM switches database connection
					if toolUse.Name == "select_database_connection" && !result.IsError {
						// Parse result to get new database name
						if len(result.Content) > 0 {
							var switchResult struct {
								Current string `json:"current"`
							}
							if err := json.Unmarshal([]byte(result.Content[0].Text), &switchResult); err == nil && switchResult.Current != "" {
								c.ui.PrintSystemMessage(fmt.Sprintf("Database changed to: %s", switchResult.Current))
							}
						}
						// Refresh tools to get updated descriptions
						if newTools, err := c.mcp.ListTools(reqCtx); err == nil {
							c.setTools(newTools)
						}
						// Update writable state for the new database
						c.currentDBWritable = false
						if databases, current, dbErr := c.mcp.ListDatabases(reqCtx); dbErr == nil {
							for _, db := range databases {
								if db.Name == current && db.AllowWrites {
									c.currentDBWritable = true
									break
								}
							}
						}
					}
				}
			}

			// Add tool results to conversation
			c.messages = append(c.messages, llmlib.Message{
				Role:    llmlib.RoleTool,
				Content: toolResultBlocks,
			})

			// Continue the loop to get final response
			continue
		}

		// Got final response
		close(thinkingDone)
		// Wait for ListenForEscape to restore terminal from raw mode
		time.Sleep(50 * time.Millisecond)

		finalText := extractTextFromContent(response.Content)
		c.ui.PrintAssistantResponse(finalText)

		// Add assistant's response to history
		c.messages = append(c.messages, llmlib.AssistantText(finalText))

		return nil
	}

	close(thinkingDone)
	// Wait for ListenForEscape to restore terminal from raw mode
	time.Sleep(50 * time.Millisecond)
	return fmt.Errorf("reached maximum number of tool calls (%d)", maxAgenticLoops)
}

// logDebugTokens prints a per-call debug line summarising the token
// usage reported by the provider. \r\n leads to clear an in-flight
// spinner line.
func logDebugTokens(provider string, u llmlib.TokenUsage) {
	pretty := providerDisplay(provider)
	if u.CacheCreationInputTokens > 0 || u.CacheReadInputTokens > 0 {
		percent := 0.0
		total := u.PromptTokens + u.CacheReadInputTokens
		if total > 0 {
			percent = float64(u.CacheReadInputTokens) / float64(total) * 100
		}
		fmt.Fprintf(os.Stderr,
			"\r\n[LLM] [DEBUG] %s - Prompt Cache: Created %d tokens, Read %d tokens (saved ~%.0f%% on input)\n",
			pretty, u.CacheCreationInputTokens, u.CacheReadInputTokens, percent)
	}
	fmt.Fprintf(os.Stderr,
		"\r[LLM] [DEBUG] %s - Tokens: Input %d, Output %d, Total %d\n",
		pretty, u.PromptTokens, u.CompletionTokens, u.PromptTokens+u.CompletionTokens)
}

// providerDisplay returns a human-friendly capitalisation of a
// provider name, with explicit forms for the providers we know about.
// Unknown values fall back to a simple first-letter upper-case.
func providerDisplay(provider string) string {
	switch provider {
	case "anthropic":
		return "Anthropic"
	case "openai":
		return "OpenAI"
	case "ollama":
		return "Ollama"
	case "gemini":
		return "Gemini"
	case "voyage":
		return "Voyage"
	}
	if provider == "" {
		return provider
	}
	return strings.ToUpper(provider[:1]) + provider[1:]
}

// SavePreferences saves the current preferences to disk
func (c *Client) SavePreferences() error {
	if c.preferences == nil {
		return nil
	}

	// Just save preferences as-is. The /set commands already update both
	// c.preferences and c.config, and save immediately. We don't want to
	// overwrite c.preferences.LastProvider from c.config here because
	// c.config may have been loaded from file with different values.
	return SavePreferences(c.preferences)
}

// modelSelectionResult contains the result of model selection
type modelSelectionResult struct {
	model           string
	fromSavedPref   bool // true if selected from saved preference (exact or family match)
	hadSavedPref    bool // true if there was a saved preference for this provider
	usedFamilyMatch bool // true if a newer version in the same family was selected
}

// selectModel determines the best model to use based on:
// 1. Command-line flag (if set via config)
// 2. Saved preference - exact match
// 3. Saved preference - family match (e.g., claude-opus-4-5-20251101 → claude-opus-4-5-20251217)
// 4. Default for provider (if available)
// 5. First available model from provider's list
// rawModels is the same provider's model list without the chat-capability
// filter, used only once every validated tier below has found nothing —
// so the final fallback can still name a model the provider actually
// offers instead of an unvalidated hardcoded default. Empty whenever
// availableModels itself already held something.
func (c *Client) selectModel(provider string, availableModels, rawModels []string) modelSelectionResult {
	debug := c.config.UI.Debug

	// If model was already set (via flag), use it (trust the user)
	if c.config.LLM.Model != "" {
		if debug {
			fmt.Fprintf(os.Stderr, "[DEBUG] Model set via flag: %s\n", c.config.LLM.Model)
		}
		return modelSelectionResult{model: c.config.LLM.Model, fromSavedPref: false, hadSavedPref: false}
	}

	// Check saved preference for this provider
	savedModel := c.preferences.GetModelForProvider(provider)
	if debug {
		fmt.Fprintf(os.Stderr, "[DEBUG] Saved model preference for %s: %q\n", provider, savedModel)
		if len(availableModels) > 0 {
			fmt.Fprintf(os.Stderr, "[DEBUG] Available models (%d): %v\n", len(availableModels), availableModels)
		} else {
			fmt.Fprintf(os.Stderr, "[DEBUG] No available models list (API call may have failed)\n")
		}
	}

	if savedModel != "" {
		// Try exact match first
		if isModelAvailable(savedModel, availableModels) {
			if debug {
				fmt.Fprintf(os.Stderr, "[DEBUG] Using saved model (exact match): %s\n", savedModel)
			}
			return modelSelectionResult{model: savedModel, fromSavedPref: true, hadSavedPref: true}
		}

		if debug {
			fmt.Fprintf(os.Stderr, "[DEBUG] Saved model %q not in available models, trying family match\n", savedModel)
		}

		// Try family match (e.g., claude-opus-4-5-* when saved is claude-opus-4-5-20251101)
		// This handles Anthropic releasing newer versions of the same model
		if familyMatch := findModelFamilyMatch(savedModel, availableModels); familyMatch != "" {
			if debug {
				fmt.Fprintf(os.Stderr, "[DEBUG] Family match found: %s → %s\n", savedModel, familyMatch)
			}
			return modelSelectionResult{
				model:           familyMatch,
				fromSavedPref:   true,
				hadSavedPref:    true,
				usedFamilyMatch: true,
			}
		}

		if debug {
			family := extractModelFamily(savedModel)
			fmt.Fprintf(os.Stderr, "[DEBUG] No family match found for %q (family: %q)\n", savedModel, family)
		}

		// Saved preference exists but couldn't be matched
		// Fall through to defaults, but remember we had a saved pref
	}

	hadSaved := savedModel != ""

	// Use default for provider
	defaultModel := getDefaultModelForProvider(provider)
	if isModelAvailable(defaultModel, availableModels) {
		if debug && hadSaved {
			fmt.Fprintf(os.Stderr, "[DEBUG] Falling back to provider default: %s (saved preference %q not available)\n",
				defaultModel, savedModel)
		}
		return modelSelectionResult{model: defaultModel, fromSavedPref: false, hadSavedPref: hadSaved}
	}

	// Fall back to the first available model that can hold a conversation.
	// The provider's list is not confined to chat models, so taking the
	// head of it unconditionally can land on something that rejects every
	// message it is ever sent.
	if candidate := firstChatCapableModel(availableModels); candidate != "" {
		if debug {
			fmt.Fprintf(os.Stderr, "[DEBUG] Falling back to first available chat model: %s (default %q also not available)\n",
				candidate, defaultModel)
		}
		return modelSelectionResult{model: candidate, fromSavedPref: false, hadSavedPref: hadSaved}
	}

	// Nothing in the list looks usable for chat. Fall back to the head of it
	// anyway rather than to a default the provider has not offered, so that
	// whatever the provider says about it reaches the user.
	if len(availableModels) > 0 {
		if debug {
			fmt.Fprintf(os.Stderr, "[DEBUG] Falling back to first available model: %s (no model in the list looks usable for chat)\n",
				availableModels[0])
		}
		return modelSelectionResult{model: availableModels[0], fromSavedPref: false, hadSavedPref: hadSaved}
	}

	// The capability filter left nothing at all (e.g. only an embedding
	// model is installed) — but rawModels is unfiltered, so it can still
	// hold a real conversational model the filter missed. Try the same
	// name check as above before falling back to its head, for the same
	// reason: the filter is real per-provider data, not a guess, but
	// trusting it completely here would silently reintroduce issue #255
	// if that data is ever wrong.
	if candidate := firstChatCapableModel(rawModels); candidate != "" {
		if debug {
			fmt.Fprintf(os.Stderr, "[DEBUG] Falling back to first available chat-looking model (unfiltered): %s\n", candidate)
		}
		return modelSelectionResult{model: candidate, fromSavedPref: false, hadSavedPref: hadSaved}
	}

	if len(rawModels) > 0 {
		if debug {
			fmt.Fprintf(os.Stderr, "[DEBUG] Falling back to first available model (unfiltered): %s (no chat-capable model on the list)\n",
				rawModels[0])
		}
		return modelSelectionResult{model: rawModels[0], fromSavedPref: false, hadSavedPref: hadSaved}
	}

	// Last resort: use default even if not validated
	if debug {
		fmt.Fprintf(os.Stderr, "[DEBUG] No models available, using default: %s\n", defaultModel)
	}
	return modelSelectionResult{model: defaultModel, fromSavedPref: false, hadSavedPref: hadSaved}
}

// findModelFamilyMatch finds a model in availableModels that matches the family of savedModel.
// Family matching: "claude-opus-4-5-20251101" matches "claude-opus-4-5-*"
// Returns the latest (by date suffix) matching model, or empty string if no match.
func findModelFamilyMatch(savedModel string, availableModels []string) string {
	if len(availableModels) == 0 {
		return ""
	}

	// Extract family prefix (everything before the last date segment)
	// e.g., "claude-opus-4-5-20251101" → "claude-opus-4-5-"
	family := extractModelFamily(savedModel)
	if family == "" {
		return ""
	}

	// Find all models with the SAME family (exact family match, not prefix)
	// e.g., claude-opus-4-5- should not match claude-opus-4- or claude-opus-4-5-1-
	var matches []string
	for _, m := range availableModels {
		modelFamily := extractModelFamily(m)
		if modelFamily == family {
			matches = append(matches, m)
		}
	}

	if len(matches) == 0 {
		return ""
	}

	// Return the latest version (highest date suffix)
	// Models are typically returned sorted, but sort to be safe
	sort.Strings(matches)
	return matches[len(matches)-1]
}

// extractModelFamily extracts the model family prefix from a model ID.
// Returns the prefix including trailing hyphen, or empty string if not parseable.
// Examples:
//   - "claude-opus-4-5-20251101" → "claude-opus-4-5-"
//   - "claude-sonnet-4-20250514" → "claude-sonnet-4-"
//   - "gpt-4o-mini" → "" (no date suffix pattern)
func extractModelFamily(model string) string {
	// Look for a date suffix pattern: -YYYYMMDD at the end
	// The date is 8 digits after a hyphen
	if len(model) < 9 {
		return ""
	}

	// Check if last 8 chars are digits (date)
	suffix := model[len(model)-8:]
	for _, c := range suffix {
		if c < '0' || c > '9' {
			return "" // Not a date suffix
		}
	}

	// Check there's a hyphen before the date
	if len(model) < 10 || model[len(model)-9] != '-' {
		return ""
	}

	// Return everything up to and including the hyphen before the date
	return model[:len(model)-8]
}

// nonChatModelMarkers names the model kinds that cannot hold a text
// conversation at all, as they appear in the model IDs the providers we
// support advertise.
//
// A provider's model list is not confined to chat models, and none of the
// four expose a capability flag that separates them: Ollama's /api/tags
// reports embedding models next to conversational ones, and OpenAI and
// Gemini list embedding, moderation, transcription, speech, image and video
// models the same way. The names are the only signal available, so this
// matches on the substrings those families put in their IDs:
// nomic-embed-text, text-embedding-3-small, gemini-embedding-001,
// omni-moderation-latest, whisper-1, gpt-4o-mini-tts, dall-e-3, imagen-4.0,
// veo-3.0-generate-001 and their relatives.
//
// This is deliberately conservative, and covers only the kinds whose IDs say
// what they are: a name that carries no marker is treated as a chat model,
// because guessing the other way would rule out a usable model over a
// coincidence in its name.
var nonChatModelMarkers = []string{
	"embed",
	"rerank",
	"moderation",
	"whisper",
	"transcribe",
	"-tts",
	"tts-",
	"dall-e",
	"imagen",
	"stable-diffusion",
	"veo-",
	"lyria",
}

// isChatCapableModel reports whether a model ID looks like one that can be
// used for chat, judged by the markers above. It says nothing about whether
// the model exists or whether the caller is entitled to use it.
func isChatCapableModel(model string) bool {
	lower := strings.ToLower(model)
	for _, marker := range nonChatModelMarkers {
		if strings.Contains(lower, marker) {
			return false
		}
	}
	return true
}

// firstChatCapableModel returns the first model in availableModels that looks
// usable for chat, or an empty string when the list holds none (or is empty).
func firstChatCapableModel(availableModels []string) string {
	for _, m := range availableModels {
		if isChatCapableModel(m) {
			return m
		}
	}
	return ""
}

// isModelAvailable checks if model is in the available list
// Returns true if availableModels is nil (couldn't fetch) for graceful degradation
func isModelAvailable(model string, availableModels []string) bool {
	if availableModels == nil {
		return true // Can't validate, assume available
	}
	for _, m := range availableModels {
		if m == model {
			return true
		}
	}
	return false
}

// getDefaultModelForProvider returns the default model for a provider
func getDefaultModelForProvider(provider string) string {
	switch provider {
	case "anthropic":
		return "claude-sonnet-5-5"
	case "openai":
		return "gpt-6-luna"
	case "gemini":
		return "gemini-2.5-flash"
	case "ollama":
		return "qwen3-coder:latest"
	default:
		return ""
	}
}
