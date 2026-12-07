# Testing Guide

This document describes how to run the tests for the MCP server and how
the test suites are organised.

## Test Structure

The server's tests live in three places:

- Unit tests sit beside the code they test, in every package under
  `cmd/` and `internal/`.
- Integration tests that need a database and a built server binary
  live in the `test/` directory.
- The root package holds `TestLint`, which the `make lint` target
  also covers.

## Running Tests

The `Makefile` provides a target for each suite.

In the following example, the `make test` command runs the unit tests
for every package under `cmd/` and `internal/`:

```bash
make test
```

In the following example, the `make test-integration` command runs
the integration tests in the `test/` directory against the database
named by `TEST_PGEDGE_POSTGRES_CONNECTION_STRING`:

```bash
export TEST_PGEDGE_POSTGRES_CONNECTION_STRING="postgres://user:pass@localhost/dbname"
make test-integration
```

In the following example, the `go test` command runs the tests for a
single package:

```bash
go test -v ./internal/config/...
```

## Integration Testing (Optional)

### PostgreSQL Resource Integration Tests

Comprehensive integration tests for MCP resources are available in
`internal/resources/integration_test.go`. These tests verify:

- **Version Compatibility**: Tests against PostgreSQL 14-17
- **Query Execution**: All resources execute successfully
- **NULL Handling**: TOAST columns handle NULL values correctly
- **Response Structure**: All resources return consistent JSON structure
- **Schema Changes**: Version-specific behavior (e.g., pg_stat_bgwriter vs pg_stat_checkpointer)

#### Running Resource Integration Tests

```bash
# 1. Set up PostgreSQL connection for tests
export TEST_PGEDGE_POSTGRES_CONNECTION_STRING="postgres://user:pass@localhost/dbname"

# 2. Run all integration tests
go test ./internal/resources -v -run "Integration"

# 3. Run specific compatibility tests
go test ./internal/resources -v -run "TestVersionAwareResources_Compatibility"

# 4. Test NULL handling
go test ./internal/resources -v -run "TestNullHandling_TOAST"

# 5. Test response structure
go test ./internal/resources -v -run "TestResourceResponseStructure"
```

#### Testing Against Multiple PostgreSQL Versions

To ensure compatibility across versions:

```bash
# PostgreSQL 14
docker run -d -p 5432:5432 -e POSTGRES_PASSWORD=test postgres:14
export TEST_PGEDGE_POSTGRES_CONNECTION_STRING="postgres://postgres:test@localhost/postgres"
go test ./internal/resources -v -run "Integration"

# PostgreSQL 15
docker run -d -p 5432:5432 -e POSTGRES_PASSWORD=test postgres:15
export TEST_PGEDGE_POSTGRES_CONNECTION_STRING="postgres://postgres:test@localhost/postgres"
go test ./internal/resources -v -run "Integration"

# PostgreSQL 16
docker run -d -p 5432:5432 -e POSTGRES_PASSWORD=test postgres:16
export TEST_PGEDGE_POSTGRES_CONNECTION_STRING="postgres://postgres:test@localhost/postgres"
go test ./internal/resources -v -run "Integration"

# PostgreSQL 17
docker run -d -p 5432:5432 -e POSTGRES_PASSWORD=test postgres:17
export TEST_PGEDGE_POSTGRES_CONNECTION_STRING="postgres://postgres:test@localhost/postgres"
go test ./internal/resources -v -run "Integration"
```

#### What's Tested

The integration test suite covers:

1. **Resources**:

    - pg://system_info

2. **Edge Cases**:

    - Empty result sets
    - Missing or unavailable views

#### Expected Output

```
=== RUN   TestAllResources_Integration
Testing against PostgreSQL version 17
=== RUN   TestAllResources_Integration/pg://system_info
    integration_test.go:XX: ✓ pg://system_info: Successfully executed and returned valid JSON
...
PASS
```

## Adding New Tests

### For Configuration Changes

Add tests in `internal/config/config_test.go` to verify:

- New configuration fields load correctly
- Validation catches missing required fields
- Priority system works with new fields

## Continuous Integration

All tests run automatically in CI/CD pipelines. The mock-based design ensures:

- No external service dependencies
- Fast execution (< 5 seconds for full suite)
- No large downloads or storage requirements
- Consistent results across environments
