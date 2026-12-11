# Security-Sensitive Areas

This document identifies code locations that require careful security review.

## Critical Risk Areas

Since 2.0 the server has no bundled clients, no REST `/api` endpoints and
no password-login sessions. The HTTP surface is `/mcp/v1`, `/health`, and
the OAuth endpoints under `/.well-known/` and `/oauth/`.

### Authentication (`/internal/auth/`)

**Risk Level: CRITICAL**

Files requiring security focus:

| File | Security Concern |
|------|------------------|
| `auth.go` | API token generation, hashing, expiry, token file reload |
| `users.go` | bcrypt hashing, lockout, username enumeration timing |
| `validator.go` | Which credential kinds are accepted, in what order |
| `middleware.go` | Authentication bypass, public paths, 401 challenge |
| `access.go` | Per-token and per-user database access |
| `client_ip.go` | Trusted proxy handling for the client IP address |
| `rate_limiter.go` | Brute force limits per client IP address |
| `fingerprints.go` | OAuth revocation after password or user changes |

**Review checklist:**

- [ ] Token generation uses crypto/rand
- [ ] Tokens are stored and looked up only as hashes
- [ ] Token expiry is enforced
- [ ] Failed auth attempts are rate-limited
- [ ] Error messages and timing don't leak user existence
- [ ] Removed `/api` paths need a token like any other path, never public

### OAuth Authorisation Server (`/internal/oauth/`)

**Risk Level: CRITICAL**

| File | Security Concern |
|------|------------------|
| `authorize.go` | Redirect URI validation, open redirects, CSRF |
| `redirect.go` | Exact redirect URI matching rules |
| `register.go` | Dynamic client registration limits |
| `token.go` | PKCE, code replay, refresh token rotation and reuse |
| `device.go` | Device grant and verification form |
| `persist_sqlite.go` | Hashed token persistence in `auth.db` |
| `login_page.go` | Operator-supplied template and image files |

**Review checklist:**

- [ ] A redirect URI must match the client's registration and the
      current `allowed_redirect_uris`
- [ ] Untrusted client or redirect errors never redirect the browser
- [ ] PKCE `S256` is mandatory
- [ ] Codes and refresh tokens are single-use; replay revokes the family

### SQL Execution (`/internal/tools/`)

**Risk Level: CRITICAL**

| File | Security Concern |
|------|------------------|
| `query_database.go` | Arbitrary SQL by design; row limits |
| `readonly_guard.go` | Read-only enforcement for `allow_writes: false` |
| `count_rows.go` | `where` parameter filtering |
| `execute_explain.go` | Information disclosure |
| `custom_tool.go` | Operator-defined SQL tools |
| `database_switching.go` | Access checks when changing database |

**Review checklist:**

- [ ] Identifier and value inputs use quoting or parameters
- [ ] Read-only checks cover quoted identifiers and nested SQL
- [ ] Database access is filtered by `internal/auth/access.go`
- [ ] Sensitive data is not logged

### Database Connections (`/internal/database/`)

**Risk Level: HIGH**

| File | Security Concern |
|------|------------------|
| `client_manager.go` | Per-token connection isolation |
| `connection.go` | Connection strings and credentials |

**Review checklist:**

- [ ] Connections are keyed per token so sessions stay isolated
- [ ] No plaintext credentials in logs or errors
- [ ] Connection strings sanitised in errors

## High Risk Areas

### MCP Protocol Handler (`/internal/mcp/`)

**Risk Level: HIGH**

| File | Security Concern |
|------|------------------|
| `http_server.go` | Request size limits, routing, `/health` |
| `origin.go` | Origin checks against DNS rebinding |
| `server.go` | Input validation, request parsing |

**Review checklist:**

- [ ] All input validated before use
- [ ] Error messages are generic externally
- [ ] Request size limits enforced
- [ ] Malformed requests handled safely

## Medium Risk Areas

### Configuration (`/internal/config/`)

**Risk Level: MEDIUM**

| Concern | Check |
|---------|-------|
| Secret loading | Environment variables preferred |
| Default values | No default credentials |
| Removed settings | Warnings name the setting, never its value |
| Auth validation | Never start with auth enabled but effectively open |

## Code Patterns to Flag

### Always Flag

```go
// SQL string concatenation - ALWAYS VULNERABLE
query := "SELECT * FROM users WHERE id = " + userID
query := fmt.Sprintf("SELECT * FROM users WHERE id = %s", userID)

// Weak random for security purposes
import "math/rand"  // Should be crypto/rand for tokens

// Credential in code
password := "hardcoded_password"
apiKey := "sk-..."

// Logging sensitive data
log.Printf("User password: %s", password)
log.Printf("Connection string: %s", connStr)  // May contain password
```

### Review Carefully

```go
// Error messages with internal details
return fmt.Errorf("user %s not found in database %s", username, dbName)

// Non-constant-time comparison for secrets
if token == storedToken {  // Timing attack possible

// File operations with user input
os.Open(userProvidedPath)  // Path traversal risk

// Command execution
exec.Command(userInput)  // Command injection risk
```

### Acceptable Patterns

```go
// Parameterized queries - SAFE
row := db.QueryRow(ctx, "SELECT * FROM users WHERE id = $1", userID)

// Crypto random - SAFE
token := make([]byte, 32)
crypto_rand.Read(token)

// Constant-time comparison - SAFE
subtle.ConstantTimeCompare([]byte(token), []byte(storedToken))

// Password hashing - SAFE
bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
```

## Security Boundaries

### Trust Boundaries

```
UNTRUSTED                    TRUST BOUNDARY                    TRUSTED
─────────────────────────────────────────────────────────────────────────
User input                        │
API requests        ────────────▶ │ ────────────▶  Validated data
MCP protocol                      │                Server logic
                                  │                Database queries
                                  │
External DBs        ◀──────────── │ ◀────────────  Query results
                                  │                (filtered by auth)
```

### Data Classification

| Classification | Examples | Handling |
|----------------|----------|----------|
| **Secret** | Passwords, tokens, API keys | Encrypted, never logged |
| **Sensitive** | User emails, connection strings | Encrypted at rest |
| **Internal** | Query results, metrics | Access controlled |
| **Public** | Schema info, tool names | No restrictions |

## Incident Response Locations

If a security issue is found, these files may need updates:

| Issue Type | Files to Check |
|------------|----------------|
| Auth bypass | `/internal/auth/`, `/internal/oauth/`, all MCP tools |
| SQL injection | All `*_test.go` files, MCP tools |
| Credential leak | Logging configuration, error handlers |
| OAuth issue | `/internal/oauth/`, `auth.db` persistence |
