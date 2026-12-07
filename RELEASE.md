# Release Process

This document describes how to create releases for the pgEdge Natural
Language Agent using GoReleaser.

## Prerequisites

- Go 1.26.11 or higher
- GoReleaser installed (`go install github.com/goreleaser/goreleaser@latest`)
- GitHub token with repo write permissions (for creating releases)

## Release Artifacts

Each release creates the following artifacts:

### 1. Server Binaries (`pgedge-postgres-mcp-server_*`)

- Linux: amd64, arm64
- macOS: amd64, arm64
- Windows: amd64

Architecture-specific archives containing:

- `pgedge-postgres-mcp` binary
- Documentation (README.md, LICENSE.md, docs/)
- Example configuration files

As of 2.0.0, releases no longer include the `pgedge-nla-cli` and
`pgedge-nla-web` archives; see
[Upgrading to 2.0.0](docs/guide/upgrading-2.0.md).

### 2. KB Builder

The KB Builder is no longer released from this repository. It now lives
in the standalone
[pgEdge AI Knowledgebase Builder](https://github.com/pgEdge/pgedge-ai-kb)
project; releases there publish the `pgedge-ai-kb-builder` binary and
the `kb.db` database the MCP server consumes.

## Testing Locally

Before creating a release, test the build process locally:

```bash
# Run the test script
./test-goreleaser.sh
```

This will:

1. Run all tests
2. Create a snapshot build without publishing
3. Generate all release artifacts in `dist/`

Verify the generated archives:

```bash
# Extract and test server binary
tar -xzf dist/pgedge-postgres-mcp-server_*_linux_x86_64.tar.gz
./pgedge-postgres-mcp --help
```

## Creating a Release

### 1. Prepare the Release

Update version information and changelog:

```bash
# Review changes since last release
git log $(git describe --tags --abbrev=0)..HEAD --oneline

# Update documentation if needed
vim README.md
vim docs/index.md
```

### 2. Create and Push Tag

```bash
# Create an annotated tag
git tag -a v1.0.0 -m "Release v1.0.0"

# Push the tag to trigger release workflow
git push origin v1.0.0
```

### 3. Automated Release Process

When you push a tag starting with `v`, the GitHub Actions workflow
(`.github/workflows/release.yml`) will automatically:

1. Check out the code
2. Set up Go
3. Run the Go unit tests
4. Execute GoReleaser to:
   - Build binaries for all platforms
   - Create archives
   - Generate checksums
   - Create GitHub release with changelog
   - Upload all artifacts

### 4. Monitor the Release

Check the GitHub Actions workflow:

```
https://github.com/pgEdge/pgedge-postgres-mcp/actions
```

Once complete, verify the release:

```
https://github.com/pgEdge/pgedge-postgres-mcp/releases
```

## Release Workflow Details

### GitHub Actions Workflow

The `.github/workflows/release.yml` workflow:

- **Trigger**: Push of tags matching `v*`
- **Permissions**: Writes to releases and packages
- **Steps**:
  1. Checkout with full history
  2. Set up Go
  3. Run the Go unit tests
  4. Execute GoReleaser with `.goreleaser-amd64.yaml` and
     `.goreleaser-arm64.yaml`

### GoReleaser Configuration

The `.goreleaser-amd64.yaml` and `.goreleaser-arm64.yaml` configurations:

- **Builds**: The server binary
- **Archives**: Platform-specific tarballs/zips
- **Checksums**: SHA256 for all artifacts
- **Changelog**: Auto-generated from conventional commits
- **Source**: Includes source archive

## Version Numbering

Follow semantic versioning (semver):

- **Major** (v1.0.0 → v2.0.0): Breaking changes
- **Minor** (v1.0.0 → v1.1.0): New features, backwards-compatible
- **Patch** (v1.0.0 → v1.0.1): Bug fixes, backwards-compatible

## Changelog Format

Use conventional commit format for automatic changelog generation:

```bash
feat: Add new similarity search feature
fix: Resolve authentication token expiry issue
sec: Update dependencies to address CVE-2024-xxxxx
docs: Update deployment guide
test: Add integration tests for OAuth sign-in
chore: Update CI/CD configuration
```

## Post-Release Tasks

After a successful release:

1. **Verify Downloads**: Test downloading and extracting artifacts
2. **Update Documentation**: Ensure docs reflect the new version
3. **Announce**: Update README badges, notify users
4. **Monitor**: Watch for issues from users

## Troubleshooting

### Build Fails in CI

- Check GitHub Actions logs
- Verify all tests pass locally

### GoReleaser Errors

```bash
# Validate configuration
goreleaser check

# Test locally first
./test-goreleaser.sh
```

### Missing Artifacts

- Verify the GoReleaser configurations include all necessary files
- Ensure example configs are present

## Manual Release (Fallback)

If automated release fails, you can release manually:

```bash
# Set GitHub token
export GITHUB_TOKEN="your-github-token"

# Run goreleaser manually
goreleaser release --clean
```

## Related Documentation

- [GoReleaser Documentation](https://goreleaser.com/)
- [GitHub Actions Documentation](https://docs.github.com/en/actions)
- [Semantic Versioning](https://semver.org/)
- [Conventional Commits](https://www.conventionalcommits.org/)
