# Development Guide

This guide covers building, testing, and developing the pgEdge Postgres MCP
Server.

## Prerequisites

- **Go 1.26.11 or later** - [Download](https://go.dev/dl/)
- **Make** - Build automation (optional but recommended)
- **golangci-lint** - Code linting (optional)

```bash
# Install golangci-lint
go install github.com/golangci/golangci-lint/cmd/golangci-lint@latest
```

## Building

### Quick Start

In the following example, the `make build` command builds the server:

```bash
make build
```

The command creates the `bin/pgedge-postgres-mcp` binary. The `make server`
target is an alias; the following command builds the binary without Make:

```bash
go build -o bin/pgedge-postgres-mcp ./cmd/pgedge-pg-mcp-svr
```

### Building for Multiple Platforms

Build for all supported platforms:

```bash
make build-all
```

Build for specific platforms:

```bash
make build-linux    # Linux (amd64)
make build-darwin   # macOS (amd64 and arm64)
make build-windows  # Windows (amd64)
```

### Clean Build Artifacts

```bash
make clean          # Remove the server binaries
```

## Testing

### Running All Tests

In the following example, the `make test` command runs the unit tests for
every package under `cmd` and `internal`:

```bash
make test
# or
go test -v ./cmd/... ./internal/...
```

### Test Coverage

The following commands report coverage and generate an HTML report:

```bash
go test -cover ./cmd/... ./internal/...
go test -coverprofile=coverage.out ./cmd/... ./internal/...
go tool cover -html=coverage.out
```

### Integration Tests

Integration tests require a running PostgreSQL instance:

```bash
# Start PostgreSQL (example using Docker)
docker run -d --name postgres-test \
  -e POSTGRES_PASSWORD=postgres \
  -e POSTGRES_DB=testdb \
  -p 5432:5432 \
  postgres:17

# Set connection string
export TEST_PGEDGE_POSTGRES_CONNECTION_STRING="postgres://postgres:postgres@localhost:5432/testdb?sslmode=disable"

# Run integration tests
make test-integration
```

## Code Quality

### Linting

Lint all code:

```bash
make lint
```

The `make lint` target runs `golangci-lint` over the `cmd`, `internal`, and
`test` directories:

```bash
golangci-lint run ./cmd/... ./internal/... ./test/...
```

### Formatting

Format all code:

```bash
make fmt
# or
go fmt ./...
```

Check formatting without modifying files:

```bash
gofmt -l .
```

### Running go vet

Check for common Go issues:

```bash
go vet ./...
```

### Checking Dependencies for Vulnerabilities

Check the module's dependencies against the Go vulnerability database:

```bash
make vulncheck
```

The target uses `govulncheck`, whose call-graph analysis distinguishes an
advisory affecting a dependency from one affecting a function this project
calls; it may still report an informational package- or module-level
finding when no reachable symbol exists.
Install the tool with the following command:

```bash
go install golang.org/x/vuln/cmd/govulncheck@latest
```

The target exits non-zero when it finds a reachable vulnerability, so you can
use it as a gate. Note that findings in the standard library reflect the Go
toolchain you build with, so an out-of-date local installation reports issues
that continuous integration, which tracks the latest patch release, does not;
upgrade Go before investigating a standard library finding.

## Development Workflow

### 1. Clone and Setup

```bash
git clone https://github.com/pgEdge/pgedge-postgres-mcp.git
cd pgedge-postgres-mcp
go mod download
```

### 2. Make Changes

Edit the code in your preferred editor. The codebase follows standard Go project structure:

- `cmd/` - Application entry points
- `internal/` - Internal packages
    - `mcp/` - MCP protocol implementation
    - `auth/` - Authentication
    - `config/` - Configuration management
    - `database/` - PostgreSQL integration
    - `tools/` - MCP tool implementations
    - `oauth/` - OAuth authorisation server

### 3. Test Your Changes

```bash
# Run the unit tests
make test

# Check test coverage
go test -cover ./internal/...
```

### 4. Lint and Format

```bash
# Format code
make fmt

# Run linter
make lint
```

### 5. Build and Verify

```bash
# Build
make build

# Test the binary
./bin/pgedge-postgres-mcp -help
```

## Package Management

### Adding Dependencies

```bash
# Add a new dependency
go get github.com/example/package@latest

# Update go.mod and go.sum
go mod tidy
```

### Updating Dependencies

```bash
# Update all dependencies
go get -u ./...
go mod tidy

# Update a specific dependency
go get -u github.com/example/package@latest
go mod tidy
```

### Verifying Dependencies

```bash
# Verify module checksums
go mod verify

# Download dependencies
go mod download
```

## Debugging

### Server Debugging

Enable debug logging:

```bash
./bin/pgedge-postgres-mcp -debug
```

Debug with specific log levels for different components:

```bash
# Database operation logging
export PGEDGE_DB_LOG_LEVEL="info"    # Basic info: connections, metadata loading, errors
export PGEDGE_DB_LOG_LEVEL="debug"   # Detailed: pool config, schema counts, query details
export PGEDGE_DB_LOG_LEVEL="trace"   # Very detailed: full queries, row counts, timings

# Run with logging enabled
./bin/pgedge-postgres-mcp
```

### Using Delve Debugger

Install Delve:

```bash
go install github.com/go-delve/delve/cmd/dlv@latest
```

Debug the server:

```bash
dlv debug ./cmd/pgedge-pg-mcp-svr -- -debug
```

Debug tests:

```bash
dlv test ./internal/mcp
```

## Profiling

### CPU Profiling

```bash
go test -cpuprofile=cpu.prof -bench=. ./internal/...
go tool pprof cpu.prof
```

### Memory Profiling

```bash
go test -memprofile=mem.prof -bench=. ./internal/...
go tool pprof mem.prof
```

## Contributing

### Before Submitting a Pull Request

1. **Run all tests**: `make test`
2. **Run linter**: `make lint`
3. **Format code**: `make fmt`
4. **Update documentation** if you changed user-facing behavior
5. **Add tests** for new functionality
6. **Update CHANGELOG** (if present) with your changes

### Commit Message Guidelines

Follow conventional commits format:

```
feat: add support for PostgreSQL 17
fix: resolve connection timeout issue
docs: update installation instructions
test: add tests for authentication flow
chore: update dependencies
```

## Test Organization

### Server Tests

- **Unit Tests**: Test individual components in isolation
    - `internal/mcp/*_test.go` - MCP protocol tests
    - `internal/auth/*_test.go` - Authentication tests
    - `internal/config/*_test.go` - Configuration tests
    - `internal/database/*_test.go` - Database integration tests
    - `internal/tools/*_test.go` - Tool implementation tests

- **Integration Tests**: Test complete workflows
    - `test/*_test.go` - End-to-end integration tests

## Common Development Tasks

### Adding a New MCP Tool

1. Create tool implementation in `internal/tools/`
2. Register tool in `internal/tools/context_aware_provider.go`
3. Add tests in `internal/tools/*_test.go`
4. Update documentation in `docs/reference/tools.md`

### Adding a New MCP Resource

1. Create resource implementation in `internal/resources/`
2. Register resource in the server initialization
3. Add tests
4. Update documentation in `docs/reference/resources.md`

### Modifying Authentication

1. Update `internal/auth/` package
2. Add/modify tests in `internal/auth/*_test.go`
3. Update documentation in `docs/guide/authentication.md`
4. Consider security implications (see `docs/guide/security.md`)

## Troubleshooting Development Issues

### Build Errors

**Problem**: "cannot find package"

**Solution**: Run `go mod download` and `go mod tidy`

**Problem**: "module declares its path as X but was required as Y"

**Solution**: Check your `go.mod` file for correct module path

### Test Failures

**Problem**: Integration tests fail with "connection refused"

**Solution**: Ensure PostgreSQL is running and connection string is correct

**Problem**: "golangci-lint: command not found"

**Solution**: Install golangci-lint: `go install github.com/golangci/golangci-lint/cmd/golangci-lint@latest`

### IDE Setup

For VSCode, recommended settings (`.vscode/settings.json`):

```json
{
  "go.lintTool": "golangci-lint",
  "go.lintOnSave": "workspace",
  "go.formatTool": "gofmt",
  "editor.formatOnSave": true,
  "go.testFlags": ["-v"]
}
```

## See Also

- [Architecture](architecture.md) - System architecture and design
- [Testing](testing.md) - Detailed testing guide and coverage
- [CI/CD](ci-cd.md) - Continuous integration and deployment
- [MCP Protocol Reference](../developers/mcp-protocol.md) - MCP protocol details
