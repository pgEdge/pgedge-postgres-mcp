.PHONY: all build build-server clean clean-server test test-server test-integration run install help lint lint-server vulncheck fmt format gofmt

# Binary names and directories
SERVER_BINARY=pgedge-postgres-mcp
BIN_DIR=bin
SERVER_CMD_DIR=cmd/pgedge-pg-mcp-svr

# Build variables
GO=go
GOFLAGS=-v

# Default target - build all binaries
all: build

# Build the server binary
build: build-server

# Build the server binary
build-server: server
server:
	@echo "Building $(SERVER_BINARY)..."
	@mkdir -p $(BIN_DIR)
	$(GO) build $(GOFLAGS) -o $(BIN_DIR)/$(SERVER_BINARY) ./$(SERVER_CMD_DIR)
	@echo "Server build complete: $(BIN_DIR)/$(SERVER_BINARY)"

# Build for multiple platforms (server only for now)
build-all: build-linux build-darwin build-windows

build-linux:
	@echo "Building server for Linux..."
	@mkdir -p $(BIN_DIR)
	GOOS=linux GOARCH=amd64 $(GO) build $(GOFLAGS) -o $(BIN_DIR)/$(SERVER_BINARY)-linux-amd64 ./$(SERVER_CMD_DIR)
	@echo "Linux build complete: $(BIN_DIR)/$(SERVER_BINARY)-linux-amd64"

build-darwin:
	@echo "Building server for macOS..."
	@mkdir -p $(BIN_DIR)
	GOOS=darwin GOARCH=amd64 $(GO) build $(GOFLAGS) -o $(BIN_DIR)/$(SERVER_BINARY)-darwin-amd64 ./$(SERVER_CMD_DIR)
	GOOS=darwin GOARCH=arm64 $(GO) build $(GOFLAGS) -o $(BIN_DIR)/$(SERVER_BINARY)-darwin-arm64 ./$(SERVER_CMD_DIR)
	@echo "macOS builds complete: $(BIN_DIR)/$(SERVER_BINARY)-darwin-{amd64,arm64}"

build-windows:
	@echo "Building server for Windows..."
	@mkdir -p $(BIN_DIR)
	GOOS=windows GOARCH=amd64 $(GO) build $(GOFLAGS) -o $(BIN_DIR)/$(SERVER_BINARY)-windows-amd64.exe ./$(SERVER_CMD_DIR)
	@echo "Windows build complete: $(BIN_DIR)/$(SERVER_BINARY)-windows-amd64.exe"

# Clean all build artifacts
clean: clean-server
	@echo "All clean complete"

# Clean server artifacts
clean-server:
	@echo "Cleaning server artifacts..."
	rm -f $(BIN_DIR)/$(SERVER_BINARY)
	rm -f $(BIN_DIR)/$(SERVER_BINARY)-linux-*
	rm -f $(BIN_DIR)/$(SERVER_BINARY)-darwin-*
	rm -f $(BIN_DIR)/$(SERVER_BINARY)-windows-*
	@echo "Server clean complete"

# Run all tests
test: test-server

# Run unit tests for every package under cmd and internal. The test/
# directory holds integration tests that need a database and a built
# binary, so it has its own target. The root package only holds TestLint,
# which make lint already covers.
test-server:
	@echo "Running server tests..."
	$(GO) test -v ./cmd/... ./internal/...

# Run integration tests (requires TEST_PGEDGE_POSTGRES_CONNECTION_STRING)
test-integration:
	@echo "Running integration tests..."
	$(GO) test -v ./test/...

# Run with example environment
run:
	@if [ ! -f .env ]; then \
		echo "Error: .env file not found. Copy configs/.env.example to .env and configure it."; \
		exit 1; \
	fi
	@echo "Running $(SERVER_BINARY)..."
	@export $$(cat .env | xargs) && $(BIN_DIR)/$(SERVER_BINARY)

# Install dependencies
deps:
	@echo "Installing dependencies..."
	$(GO) mod download
	$(GO) mod tidy
	@echo "Dependencies installed"

# Install the server binary to GOPATH/bin
install: build
	@echo "Installing $(SERVER_BINARY) to $$(go env GOPATH)/bin..."
	$(GO) install ./$(SERVER_CMD_DIR)
	@echo "Install complete: $(SERVER_BINARY)"

# Format code (excludes bin/ directory which contains non-Go files with .go extension)
fmt:
	@echo "Formatting code..."
	$(GO) fmt ./cmd/... ./internal/... ./test/...
	@echo "Format complete"

# Alias for fmt
format: fmt

# Run gofmt directly (shows files that would change, then formats)
# Excludes bin/ directory which contains non-Go files with .go extension
gofmt:
	@echo "Running gofmt..."
	@find . -name '*.go' -not -path './bin/*' -exec gofmt -l -w {} +
	@echo "gofmt complete"

# Run linter on all code (requires golangci-lint)
# Explicitly specifies directories to avoid bin/ which contains non-Go files with .go extension
lint:
	@echo "Running linter on all code..."
	@if command -v golangci-lint >/dev/null 2>&1; then \
		golangci-lint run ./cmd/... ./internal/... ./test/...; \
	elif [ -f "$$(go env GOPATH)/bin/golangci-lint" ]; then \
		$$(go env GOPATH)/bin/golangci-lint run ./cmd/... ./internal/... ./test/...; \
	else \
		echo "golangci-lint not found. Install it with:"; \
		echo "  go install github.com/golangci/golangci-lint/cmd/golangci-lint@latest"; \
		echo "  or visit https://golangci-lint.run/usage/install/"; \
	fi

# Run linter on server code
lint-server:
	@echo "Running linter on server code..."
	@if command -v golangci-lint >/dev/null 2>&1; then \
		golangci-lint run ./internal/mcp/... ./internal/auth/... ./internal/config/... ./internal/database/... ./internal/resources/... ./internal/tools/... ./internal/tracing/... ./$(SERVER_CMD_DIR)/...; \
	elif [ -f "$$(go env GOPATH)/bin/golangci-lint" ]; then \
		$$(go env GOPATH)/bin/golangci-lint run ./internal/mcp/... ./internal/auth/... ./internal/config/... ./internal/database/... ./internal/resources/... ./internal/tools/... ./internal/tracing/... ./$(SERVER_CMD_DIR)/...; \
	else \
		echo "golangci-lint not found. Install it with:"; \
		echo "  go install github.com/golangci/golangci-lint/cmd/golangci-lint@latest"; \
		echo "  or visit https://golangci-lint.run/usage/install/"; \
	fi

# Check dependencies for known vulnerabilities (requires govulncheck)
# govulncheck's call-graph analysis prioritizes vulnerabilities this code can
# actually reach over every advisory affecting a dependency, though it still
# reports informational package- and module-level findings when no reachable
# symbol is found.
# Note that findings in the standard library reflect the toolchain in use, so
# an out-of-date local Go installation reports issues that CI, which tracks the
# latest patch release, does not.
# Unlike the lint targets, a missing tool is an error rather than a warning: a
# security check that passes silently because it never ran is worse than none.
# govulncheck's own non-zero exit on findings is propagated, so this target is
# usable as a gate.
vulncheck:
	@echo "Running govulncheck over the module..."
	@if command -v govulncheck >/dev/null 2>&1; then \
		govulncheck ./...; \
	elif [ -n "$$(go env GOBIN)" ] && [ -x "$$(go env GOBIN)/govulncheck" ]; then \
		$$(go env GOBIN)/govulncheck ./...; \
	elif [ -x "$$(go env GOPATH)/bin/govulncheck" ]; then \
		$$(go env GOPATH)/bin/govulncheck ./...; \
	else \
		echo "govulncheck not found. Install it with:"; \
		echo "  go install golang.org/x/vuln/cmd/govulncheck@latest"; \
		echo "  or visit https://go.dev/doc/tutorial/govulncheck"; \
		exit 1; \
	fi

# Show help
help:
	@echo "pgEdge Postgres MCP - Makefile commands:"
	@echo ""
	@echo "Building:"
	@echo "  make                - Build the MCP server (default)"
	@echo "  make build          - Build the MCP server"
	@echo "  make server         - Build the MCP server"
	@echo "  make build-server   - Build the MCP server (alias)"
	@echo "  make build-all      - Build for all platforms"
	@echo "  make build-linux    - Build for Linux (amd64)"
	@echo "  make build-darwin   - Build for macOS (amd64 and arm64)"
	@echo "  make build-windows  - Build for Windows (amd64)"
	@echo ""
	@echo "Testing:"
	@echo "  make test           - Run all tests"
	@echo "  make test-server    - Run server tests only"
	@echo "  make test-integration - Run integration tests (needs a database)"
	@echo ""
	@echo "Formatting:"
	@echo "  make fmt            - Format Go code with go fmt"
	@echo "  make format         - Format Go code with go fmt (alias)"
	@echo "  make gofmt          - Format Go code with gofmt directly"
	@echo ""
	@echo "Linting:"
	@echo "  make lint           - Run linter on all code"
	@echo "  make lint-server    - Run linter on server code only"
	@echo ""
	@echo "Security:"
	@echo "  make vulncheck      - Check dependencies for known vulnerabilities"
	@echo ""
	@echo "Cleaning:"
	@echo "  make clean          - Remove all build artifacts"
	@echo "  make clean-server   - Remove server artifacts only"
	@echo ""
	@echo "Other:"
	@echo "  make run            - Run server with environment from .env file"
	@echo "  make deps           - Install/update dependencies"
	@echo "  make install        - Install the server to GOPATH/bin"
	@echo "  make help           - Show this help message"
	@echo ""
	@echo "Knowledgebase:"
	@echo "  The kb-builder tool that produces kb.db is now in its own"
	@echo "  project: https://github.com/pgEdge/pgedge-ai-kb"
