#!/bin/bash

#--------------------------------------------------------------------------
#
# pgEdge MCP GoReleaser Test Script
#
# Copyright (c) 2025 - 2026, pgEdge, Inc.
# This software is released under The PostgreSQL License
#
#--------------------------------------------------------------------------

# Test script for GoReleaser configuration
# This script tests the GoReleaser build locally without creating a release

set -e

echo "========================================="
echo "Testing GoReleaser Configuration"
echo "========================================="
echo ""

# Check if goreleaser is installed
if ! command -v goreleaser &> /dev/null; then
    echo "Error: goreleaser is not installed"
    echo "Install with: go install github.com/goreleaser/goreleaser@latest"
    echo "Or visit: https://goreleaser.com/install/"
    exit 1
fi

echo "✓ GoReleaser found: $(goreleaser --version | head -n1)"
echo ""

# Clean previous test builds
echo "Cleaning previous builds..."
rm -rf dist/
echo "✓ Cleanup complete"
echo ""

# Run tests
echo "Running Go tests..."
go test ./... || {
    echo "✗ Tests failed"
    exit 1
}
echo "✓ Tests passed"
echo ""

# Test goreleaser build
echo "Testing GoReleaser build (snapshot mode)..."
goreleaser release --snapshot --clean --skip=publish

echo ""
echo "========================================="
echo "Build Test Complete!"
echo "========================================="
echo ""
echo "Generated artifacts in dist/:"
ls -lh dist/*.tar.gz dist/*.zip 2>/dev/null || true
echo ""
echo "Checksums:"
cat dist/checksums.txt 2>/dev/null || echo "No checksums file found"
echo ""
echo "To test a specific archive, extract it and test the binary:"
echo "  tar -xzf dist/pgedge-nla-server_*_linux_x86_64.tar.gz"
echo "  ./pgedge-postgres-mcp --version"
echo ""
