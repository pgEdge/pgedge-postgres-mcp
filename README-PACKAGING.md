# pgEdge Natural Language Agent - Packaging Guide

This document provides guidance for creating native OS packages (RPM/DEB) for the
pgEdge Natural Language Agent. The project produces two separate packages:

1. **pgedge-postgres-mcp** - MCP server with HTTP/HTTPS API
2. **pgedge-nla-kb** - Pre-built knowledgebase database (optional)

As of 2.0.0 the command-line and web clients are no longer built or
packaged. The `pgedge-postgres-mcp` package declares `Obsoletes` (RPM) and
`Replaces`/`Breaks` (DEB) for `pgedge-nla-cli` and `pgedge-nla-web` below
2.0.0, so upgrading removes the old client packages. On Debian and Ubuntu,
`apt upgrade` holds the server back whilst the old clients are installed;
use `apt full-upgrade` or `apt install pgedge-postgres-mcp` instead. An
edited nginx configuration from the old web package is kept as `.rpmsave`
(RPM) or left until purge (DEB). The RPM spec is
`pkg/rpm/pgedge-postgres-mcp.spec`.

## Prerequisites for Building

- Go 1.26.11 or higher
- make
- git

## Build Process

### 1. MCP Server Package (`pgedge-postgres-mcp`)

**Build Command:**
```bash
cd /path/to/pgedge-postgres-mcp
make clean-server
make build-server
```

**Binary Location:**
```
bin/pgedge-postgres-mcp
```

**Files to Include:**

```
/usr/bin/pgedge-postgres-mcp                  # Main server binary
/etc/pgedge/mcp-server.yaml                 # Default configuration
/etc/pgedge/mcp-server.env                  # Environment variables template
/usr/lib/systemd/system/pgedge-postgres-mcp.service  # Systemd unit
/usr/share/doc/pgedge-postgres-mcp/README.md  # Documentation
/usr/share/doc/pgedge-postgres-mcp/LICENSE    # License file
/var/lib/pgedge/nla-server/                 # Data directory (create empty)
                                            # - tokens.json (API tokens)
                                            # - users.json (user credentials)
                                            # - auth.db (OAuth state, when enabled)
/var/log/pgedge/nla-server/                 # Log directory (create empty)
```

**Default Configuration File** (`/etc/pgedge/mcp-server.yaml`):
```yaml
# pgEdge Natural Language Agent - Server Configuration
# See: https://github.com/pgEdge/pgedge-postgres-mcp/blob/main/docs/configuration.md

# Database connection settings
database:
  host: localhost
  port: 5432
  database: postgres
  user: postgres
  # Password can be set via PGEDGE_DB_PASSWORD or PGPASSWORD environment variable
  sslmode: prefer

# HTTP server settings
http:
  enabled: true
  address: "localhost:8080"

  # TLS/HTTPS configuration (optional)
  tls:
    enabled: false
    # cert_file: /etc/pgedge/certs/server.crt
    # key_file: /etc/pgedge/certs/server.key

  # Authentication settings
  auth:
    enabled: true
    token_file: /var/lib/pgedge/nla-server/tokens.json
    user_file: /var/lib/pgedge/nla-server/users.json
    max_failed_attempts_before_lockout: 5  # Lock account after N failed attempts (0 = disabled)
    rate_limit_window_minutes: 15  # Time window for rate limiting
    rate_limit_max_attempts: 10  # Max failed attempts per IP per window

# Knowledgebase database (for similarity_search tool)
# Requires pgedge-nla-kb package
knowledgebase:
  enabled: true
  database_path: /usr/share/pgedge/nla-kb/kb.db

# Custom prompts and resources (optional)
# custom_definitions_path: /etc/pgedge/custom-definitions.yaml
```

**Environment Variables File** (`/etc/pgedge/nla-server.env`):

This file can be used to set sensitive configuration that shouldn't be in the main
YAML config file. It's loaded by systemd via `EnvironmentFile=`.

```bash
# pgEdge Natural Language Agent - Environment Variables
# This file is sourced by systemd service

# Database password (if not using peer authentication)
# PGEDGE_DB_PASSWORD=your-secure-password

# Embedding provider API keys (only if embedding or the knowledgebase is used)
# PGEDGE_OPENAI_API_KEY=your-openai-api-key
# PGEDGE_GEMINI_API_KEY=your-gemini-api-key

# Alternative: Full database connection string
# PGEDGE_POSTGRES_CONNECTION_STRING=postgres://user:password@host:port/database?sslmode=prefer

# Data directory (for tokens, users, and the authentication database)
# Default: /var/lib/pgedge/nla-server
# PGEDGE_DATA_DIR=/var/lib/pgedge/nla-server

# Logging level (optional)
# PGEDGE_MCP_LOG_LEVEL=info
```

**Systemd Unit File** (`/usr/lib/systemd/system/pgedge-postgres-mcp.service`):
```ini
[Unit]
Description=pgEdge Natural Language Agent - MCP Server
Documentation=https://github.com/pgEdge/pgedge-postgres-mcp
After=network.target postgresql.service
Wants=postgresql.service

[Service]
Type=simple
User=pgedge
Group=pgedge
WorkingDirectory=/var/lib/pgedge/nla-server

# Main executable
ExecStart=/usr/bin/pgedge-postgres-mcp -config /etc/pgedge/nla-server.yaml

# Environment
Environment="PGEDGE_POSTGRES_CONNECTION_STRING=postgres://postgres@localhost/postgres?sslmode=prefer"
Environment="PGEDGE_DATA_DIR=/var/lib/pgedge/nla-server"
EnvironmentFile=-/etc/pgedge/nla-server.env

# Security settings
NoNewPrivileges=true
PrivateTmp=true
ProtectSystem=strict
ProtectHome=true
ReadWritePaths=/var/lib/pgedge/nla-server /var/log/pgedge/nla-server
ProtectKernelTunables=true
ProtectKernelModules=true
ProtectControlGroups=true
RestrictRealtime=true
RestrictNamespaces=true
RestrictSUIDSGID=true
LockPersonality=true

# Resource limits
LimitNOFILE=65536
LimitNPROC=4096

# Logging
StandardOutput=journal
StandardError=journal
SyslogIdentifier=pgedge-postgres-mcp

# Restart policy
Restart=on-failure
RestartSec=5s

[Install]
WantedBy=multi-user.target
```

**Post-Install Script Actions:**
```bash
# Create pgedge user/group if not exists
if ! getent group pgedge >/dev/null; then
    groupadd -r pgedge
fi
if ! getent passwd pgedge >/dev/null; then
    useradd -r -g pgedge -d /var/lib/pgedge -s /sbin/nologin -c "pgEdge Services" pgedge
fi

# Set ownership
chown -R pgedge:pgedge /var/lib/pgedge/nla-server
chown -R pgedge:pgedge /var/log/pgedge/nla-server
chmod 750 /var/lib/pgedge/nla-server
chmod 750 /var/log/pgedge/nla-server

# Set binary permissions
chmod 755 /usr/bin/pgedge-postgres-mcp

# Reload systemd
systemctl daemon-reload
```

**DO NOT INCLUDE:**
- Test files (`*_test.go`)
- Development configs (`.env`, `.env.*`)
- Build artifacts (`*.o`, `*.a`)
- Git metadata (`.git/`, `.gitignore`)
- CI/CD configs (`.github/`)
- Documentation source (`docs/`, `mkdocs.yml`)

---

### 2. Knowledgebase Database Package (`pgedge-nla-kb`)

The knowledgebase database is produced by the standalone
[pgEdge AI Knowledgebase Builder](https://github.com/pgEdge/pgedge-ai-kb)
project. The MCP server consumes `kb.db` at runtime; this package
ships the pre-built file.

This package only ships the pre-built database file; obtain it
either by building from source or by downloading a release artifact
from the standalone project, then rename it to `kb.db` before
packaging.

**Option 1: Build from Source**

```bash
# Clone and build the kb-builder tool from the standalone project
git clone https://github.com/pgEdge/pgedge-ai-kb.git
cd pgedge-ai-kb
make build

# Generate the knowledgebase database
# This requires valid API keys for embedding providers (OpenAI, Voyage, AND Ollama)
# Note that Ollama may need to run on a g4dn.xlarge instance on AWS to keep up.
# Maintain examples/pgedge-ai-kb-builder.yaml with the standard list of repos.
./bin/pgedge-ai-kb-builder -c examples/pgedge-ai-kb-builder.yaml

# The generated database is bin/pgedge-ai-kb.db.
# Rename to kb.db before packaging.
cp bin/pgedge-ai-kb.db /path/to/packaging/kb.db
```

The `make kb` target in the standalone project chains the build and
generate steps together.

**Option 2: Download a Pre-Built Release**

```bash
# Download the latest release artifact (kb.db) from the standalone project.
curl -L -o /path/to/packaging/kb.db \
    https://github.com/pgEdge/pgedge-ai-kb/releases/download/<tag>/kb.db
```

The release artifact is already named `kb.db` and is ready to package.

**Database Location:**
```
kb.db  # SQLite database with embeddings
```

**Files to Include:**

```
/usr/share/pgedge/nla-kb/kb.db              # Pre-built knowledgebase database
/usr/share/doc/pgedge-nla-kb/README.md      # Documentation
/usr/share/doc/pgedge-nla-kb/LICENSE        # License file
/usr/share/doc/pgedge-nla-kb/VERSION        # Database version/build info
```

**VERSION File Content:**
```
PGEDGE_NLA_KB_VERSION=1.0.0
BUILD_DATE=2025-01-15
POSTGRES_DOCS_VERSION=17.0
PGEDGE_DOCS_VERSION=24.12
EMBEDDING_PROVIDER=openai
EMBEDDING_MODEL=text-embedding-3-small
TOTAL_CHUNKS=12543
```

**Post-Install Script Actions:**
```bash
# Set ownership and permissions
chown -R root:root /usr/share/pgedge/nla-kb
chmod 755 /usr/share/pgedge/nla-kb
chmod 644 /usr/share/pgedge/nla-kb/kb.db

# Verify database integrity (optional)
if command -v sqlite3 >/dev/null 2>&1; then
    sqlite3 /usr/share/pgedge/nla-kb/kb.db "PRAGMA integrity_check;" >/dev/null 2>&1 || {
        echo "Warning: Knowledgebase database may be corrupted"
    }
fi
```

**Package Notes:**

- This package is **optional** and only needed if using the `similarity_search` tool
- The database must be regenerated when source documentation is updated
- Requires setting `knowledgebase.enabled: true` in server config
- Database is read-only at runtime (no write operations)
- Can be updated independently of other packages

**DO NOT INCLUDE:**
- kb-builder binary (now lives in the separate
  [pgedge-ai-kb](https://github.com/pgEdge/pgedge-ai-kb) project)
- Source documentation files
- Build configuration files
- Temporary build artifacts

---

## Data Directory Configuration

The MCP server stores persistent data in a directory specified by
`PGEDGE_DATA_DIR`. This directory contains:

| File | Description |
|------|-------------|
| `tokens.json` | API authentication tokens |
| `users.json` | User credentials (username/password) |
| `auth.db` | SQLite database for OAuth state, created only when OAuth is enabled |

### Default Locations

| Deployment | Path |
|------------|------|
| Native (systemd) | `/var/lib/pgedge/nla-server/` |
| Docker | `/app/data` |
| Development | `./data` or current working directory |

### Configuration

Set the data directory via environment variable:

```bash
# In systemd service or environment file
Environment="PGEDGE_DATA_DIR=/var/lib/pgedge/nla-server"

# In Docker
-e PGEDGE_DATA_DIR=/app/data

# For development
export PGEDGE_DATA_DIR=./data
```

### Backup Considerations

The data directory contains the token and user files and, when OAuth is
active, the `auth.db` database.
Regular backups are recommended:

```bash
# Stop service before backup for consistency
systemctl stop pgedge-postgres-mcp
cp -r /var/lib/pgedge/nla-server /backup/nla-server-$(date +%Y%m%d)
systemctl start pgedge-postgres-mcp
```

---

## Package Dependencies

### MCP Server (`pgedge-postgres-mcp`)
**Runtime Dependencies:**
- libc (glibc or musl)
- systemd (for service management)

**Recommended:**
- postgresql-server (any version 11+)

### Knowledgebase (`pgedge-nla-kb`)
**Runtime Dependencies:**
- None (standalone SQLite database)

**Optional for:**
- pgedge-postgres-mcp (enables similarity_search tool)

---

## Package Metadata

### Common Metadata
```
License: PostgreSQL License
Homepage: https://github.com/pgEdge/pgedge-postgres-mcp
Maintainer: pgEdge, Inc. <support@pgedge.com>
```

### Package Descriptions

**pgedge-postgres-mcp:**
```
Summary: pgEdge Natural Language Agent - MCP Server
Description: Model Context Protocol (MCP) server that enables natural language
 queries against PostgreSQL databases. Provides HTTP/HTTPS API with read-only
 query execution, schema analysis, and semantic search capabilities.
```

**pgedge-nla-kb:**
```
Summary: pgEdge Natural Language Agent - Knowledgebase Database
Description: Pre-built knowledgebase database containing embeddings for
 PostgreSQL and pgEdge documentation. Enables semantic search capabilities
 in the Natural Language Agent server. Optional package updated independently.
```

---

## File Permissions Reference

```
# Executables
/usr/bin/*                          0755 root:root

# Configuration files
/etc/pgedge/*.yaml                  0644 root:root

# Systemd units
/usr/lib/systemd/system/*           0644 root:root

# Data directories
/var/lib/pgedge/nla-server/         0750 pgedge:pgedge  # Data: tokens.json, users.json, auth.db

# Knowledgebase
/usr/share/pgedge/nla-kb/           0755 root:root
/usr/share/pgedge/nla-kb/kb.db      0644 root:root

# Log directories
/var/log/pgedge/nla-server/         0750 pgedge:pgedge

# Documentation
/usr/share/doc/*/                   0755 root:root
/usr/share/doc/*/*                  0644 root:root
```

---

## Production Build Verification

Before packaging, verify builds are production-ready:

```bash
# 1. Verify binaries are stripped and optimized
file bin/pgedge-postgres-mcp
# Should show: "ELF 64-bit LSB executable ... stripped"

# 2. Check for debug symbols (should be removed)
nm bin/pgedge-postgres-mcp | grep -i debug
# Should return nothing

# 3. Verify no test files in distribution
find bin/ -name "*test*"
# Should return nothing
```

---

## Installation Layout Summary

```
/etc/pgedge/
├── nla-server.yaml                 # Server config
├── nla-server.env                  # Server environment (optional)
└── custom-definitions.yaml         # Custom prompts/resources (optional)

/usr/bin/
└── pgedge-postgres-mcp              # Server binary

/usr/lib/systemd/system/
└── pgedge-postgres-mcp.service      # Server systemd unit

/usr/share/pgedge/
└── nla-kb/                        # Knowledgebase (optional package)
    └── kb.db                      # Pre-built knowledgebase database

/var/lib/pgedge/
└── nla-server/                    # Server data/state (PGEDGE_DATA_DIR)
    ├── tokens.json                # API authentication tokens
    └── users.json                 # User credentials

/var/log/pgedge/
└── nla-server/                    # Server logs (if file logging enabled)

/usr/share/doc/
├── pgedge-postgres-mcp/
│   ├── README.md
│   └── LICENSE
└── pgedge-nla-kb/
    ├── README.md
    ├── LICENSE
    └── VERSION
```

---

## Quick Start Commands (Post-Install)

Include these in package documentation:

### 1. Server Setup
```bash
# Create initial admin token
sudo -u pgedge pgedge-postgres-mcp -add-token -token-note "Admin token"

# Configure database connection
sudo vim /etc/pgedge/nla-server.yaml

# Start service
sudo systemctl enable pgedge-postgres-mcp
sudo systemctl start pgedge-postgres-mcp
sudo systemctl status pgedge-postgres-mcp
```

---

## Notes for Packagers

1. **Static Binaries**: All Go binaries are statically linked and have no external
   library dependencies beyond libc.

2. **Service User**: All services run as the `pgedge` user for security. Create
   this user during package installation.

3. **Default Configs**: Ship sane defaults that work out-of-box for testing,
   but require configuration for production (especially auth tokens).

4. **Documentation**: Include links to online documentation in package
   descriptions and README files.

5. **Systemd Integration**: Enable but don't start services by default. Users
   should configure first.

6. **Logging**: Default to systemd journal. File logging is optional and
   configured in config files.

7. **Upgrades**: Preserve configuration files during upgrades. Mark config
   files as `%config(noreplace)` in RPM or as conffiles in DEB.

8. **SELinux/AppArmor**: See security configuration sections below for
   required policy modules and profiles.

---

## SELinux Configuration (RHEL/CentOS/Fedora)

For systems with SELinux enabled, you need to provide a custom policy module to allow
the MCP server to function properly.

**SELinux Policy Module** (`pgedge-postgres-mcp.te`):

```te
policy_module(pgedge-postgres-mcp, 1.0.0)

require {
    type unconfined_t;
    type unreserved_port_t;
    type postgresql_port_t;
    type postgresql_t;
    type postgresql_exec_t;
    type init_t;
    type syslogd_t;
    type syslogd_var_run_t;
    class tcp_socket { name_bind name_connect };
    class process { setrlimit };
    class capability { setgid setuid };
    class file { read write open getattr };
    class sock_file { write };
    class unix_stream_socket { connectto };
}

# Define custom type for MCP server
type pgedge_mcp_t;
type pgedge_mcp_exec_t;
init_daemon_domain(pgedge_mcp_t, pgedge_mcp_exec_t)

# Allow binding to HTTP ports
allow pgedge_mcp_t self:tcp_socket { name_bind name_connect };
allow pgedge_mcp_t unreserved_port_t:tcp_socket { name_bind };

# Allow connecting to PostgreSQL
allow pgedge_mcp_t postgresql_port_t:tcp_socket { name_connect };
allow pgedge_mcp_t postgresql_t:unix_stream_socket { connectto };

# Allow reading/writing to data directories
files_read_etc_files(pgedge_mcp_t)
files_search_var_lib(pgedge_mcp_t)
allow pgedge_mcp_t var_lib_t:dir { search read write add_name remove_name };
allow pgedge_mcp_t var_lib_t:file { create read write open getattr unlink };

# Allow logging
logging_send_syslog_msg(pgedge_mcp_t)
allow pgedge_mcp_t syslogd_var_run_t:sock_file { write };
allow pgedge_mcp_t syslogd_t:unix_stream_socket { connectto };

# Allow reading knowledgebase database
files_read_usr_files(pgedge_mcp_t)

# Allow setuid/setgid (for systemd User= directive)
allow pgedge_mcp_t self:capability { setgid setuid };
allow pgedge_mcp_t self:process { setrlimit };
```

**Build and Install SELinux Module:**

```bash
# Compile the policy
checkmodule -M -m -o pgedge-postgres-mcp.mod pgedge-postgres-mcp.te
semodule_package -o pgedge-postgres-mcp.pp -m pgedge-postgres-mcp.mod

# Install the module
semodule -i pgedge-postgres-mcp.pp

# Label the binary
semanage fcontext -a -t pgedge_mcp_exec_t '/usr/bin/pgedge-postgres-mcp'
restorecon -v /usr/bin/pgedge-postgres-mcp

# Label data directories
semanage fcontext -a -t var_lib_t '/var/lib/pgedge/nla-server(/.*)?'
restorecon -Rv /var/lib/pgedge/nla-server
```

**Post-Install Actions** (add to package post-install script):

```bash
# Install SELinux policy if SELinux is enabled
if [ -x /usr/sbin/selinuxenabled ] && /usr/sbin/selinuxenabled; then
    # Install policy module
    /usr/sbin/semodule -i /usr/share/selinux/packages/pgedge-postgres-mcp.pp 2>/dev/null || true

    # Set file contexts
    /usr/sbin/semanage fcontext -a -t pgedge_mcp_exec_t '/usr/bin/pgedge-postgres-mcp' 2>/dev/null || true
    /usr/sbin/restorecon -v /usr/bin/pgedge-postgres-mcp 2>/dev/null || true

    /usr/sbin/semanage fcontext -a -t var_lib_t '/var/lib/pgedge/nla-server(/.*)?'  2>/dev/null || true
    /usr/sbin/restorecon -Rv /var/lib/pgedge/nla-server 2>/dev/null || true
fi
```

**Include in Package:**
```
/usr/share/selinux/packages/pgedge-postgres-mcp.pp
/usr/share/selinux/devel/include/contrib/pgedge-postgres-mcp.if
```

---

## AppArmor Configuration (Ubuntu/Debian)

For systems with AppArmor enabled, provide a profile to confine the MCP server.

**AppArmor Profile** (`/etc/apparmor.d/usr.bin.pgedge-postgres-mcp`):

```apparmor
#include <tunables/global>

/usr/bin/pgedge-postgres-mcp {
  #include <abstractions/base>
  #include <abstractions/nameservice>
  #include <abstractions/openssl>

  # Binary execution
  /usr/bin/pgedge-postgres-mcp mr,

  # Configuration files
  /etc/pgedge/** r,

  # Data directories
  /var/lib/pgedge/nla-server/** rw,
  /usr/share/pgedge/nla-server/** r,

  # Log directories
  /var/log/pgedge/nla-server/** rw,

  # Temporary files
  /tmp/** rw,
  owner /tmp/** rw,

  # Network access
  network inet stream,
  network inet6 stream,
  network inet dgram,
  network inet6 dgram,

  # PostgreSQL socket
  /var/run/postgresql/.s.PGSQL.* rw,
  /run/postgresql/.s.PGSQL.* rw,

  # System files
  /proc/sys/kernel/random/boot_id r,
  /sys/kernel/mm/transparent_hugepage/hpage_pmd_size r,
  /proc/*/stat r,
  /proc/*/status r,

  # Required for Go runtime
  /proc/sys/net/core/somaxconn r,
  @{PROC}/sys/vm/overcommit_memory r,

  # Systemd journal
  /run/systemd/journal/socket w,
  /run/systemd/journal/stdout rw,

  # Capability restrictions
  capability setuid,
  capability setgid,
  capability net_bind_service,

  # Deny sensitive operations
  deny /proc/kcore r,
  deny /boot/** r,
  deny /sys/firmware/** r,
  deny ptrace,
  deny mount,
  deny umount,

  # Signal handling
  signal (receive) set=(term, kill) peer=unconfined,
}
```

**Install AppArmor Profile** (add to package post-install script):

```bash
# Install AppArmor profile if AppArmor is enabled
if [ -x /sbin/apparmor_parser ] && [ -d /etc/apparmor.d ]; then
    # Load the profile
    /sbin/apparmor_parser -r /etc/apparmor.d/usr.bin.pgedge-postgres-mcp 2>/dev/null || true

    # Enable the profile on boot
    if [ -d /etc/apparmor.d/force-complain ]; then
        ln -sf /etc/apparmor.d/usr.bin.pgedge-postgres-mcp \
               /etc/apparmor.d/force-complain/ 2>/dev/null || true
    fi
fi
```

**Test AppArmor Profile:**

```bash
# Load in complain mode first (logs violations but doesn't block)
aa-complain /usr/bin/pgedge-postgres-mcp

# Test the service
systemctl start pgedge-postgres-mcp
systemctl status pgedge-postgres-mcp

# Check for violations
aa-logprof

# Once satisfied, switch to enforce mode
aa-enforce /usr/bin/pgedge-postgres-mcp
```

**Include in Package:**
```
/etc/apparmor.d/usr.bin.pgedge-postgres-mcp
```

**Package Dependencies** (for Ubuntu/Debian):
```
Suggests: apparmor-utils
```
