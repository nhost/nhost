#!/bin/sh
# Refresh both MCP resources from the same user snapshot as `nhost cloud`.
set -eu
cd "$(dirname "$0")"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
go build -o "$tmp/nhost" .
"$tmp/nhost" mcp gen --bundled --with-mutations=false > "$tmp/cloud_schema.graphql"
"$tmp/nhost" mcp gen --bundled --with-mutations > "$tmp/cloud_schema-with-mutations.graphql"
cp "$tmp"/*.graphql mcp/resources/
