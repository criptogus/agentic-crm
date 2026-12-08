#!/usr/bin/env bash
# Builds one MCP Bundle (.mcpb) per platform from the binaries of an existing
# GitHub release and writes server.json for the official MCP Registry.
#
# Usage: scripts/build-mcpb.sh <tag> <dir-with-release-archives> <out-dir>
# The release archives are the crm-<tag>-<os>-<arch>.tar.gz/.zip files that
# .github/workflows/release.yml publishes. Nothing is rebuilt from source.
set -euo pipefail

tag="${1:?tag, e.g. v0.25.1}"
assets="${2:?directory with release archives}"
out="${3:?output directory}"
version="${tag#v}"
repo="criptogus/agentic-crm"
server_name="io.github.criptogus/agentic-crm"

mkdir -p "$out"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

packages="[]"
for target in linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64; do
  os="${target%/*}"; arch="${target#*/}"
  base="crm-${tag}-${os}-${arch}"
  bin="crm"; platform="$os"
  if [ "$os" = windows ]; then bin="crm.exe"; platform="win32"; fi

  rm -rf "$work/x" "$work/b"; mkdir -p "$work/x" "$work/b/server"
  if [ "$os" = windows ]; then
    unzip -q "$assets/$base.zip" -d "$work/x"
  else
    tar -xzf "$assets/$base.tar.gz" -C "$work/x"
  fi
  cp "$work/x/$base/$bin" "$work/b/server/$bin"
  chmod +x "$work/b/server/$bin"
  cp "$work/x/$base/LICENSE" "$work/b/LICENSE"

  jq -n --arg version "$version" --arg platform "$platform" '{
    manifest_version: "0.3",
    name: "agentic-crm",
    display_name: "Agentic CRM",
    version: $version,
    description: "Open-source CRM run by AI agents over MCP, with approvals and tracked commitments.",
    author: { name: "Gustavo Caetano", url: "https://github.com/criptogus" },
    repository: { type: "git", url: "https://github.com/criptogus/agentic-crm" },
    homepage: "https://github.com/criptogus/agentic-crm",
    license: "Apache-2.0",
    keywords: ["crm", "sales", "agents", "mcp", "self-hosted"],
    server: {
      type: "binary",
      entry_point: "server/crm",
      mcp_config: {
        command: "${__dirname}/server/crm",
        args: ["mcp", "--workspace", "${user_config.workspace}", "--token-file", "${user_config.token_file}"]
      }
    },
    user_config: {
      workspace: {
        type: "directory",
        title: "CRM workspace",
        description: "Folder created by `crm setup` (holds the SQLite database).",
        required: true,
        default: "${HOME}/crm"
      },
      token_file: {
        type: "file",
        title: "Agent token file",
        description: "Token file for this agent, created by `crm setup` under <workspace>/tokens/.",
        required: true
      }
    },
    compatibility: { platforms: [$platform] }
  }' > "$work/b/manifest.json"

  name="agentic-crm-mcp-${tag}-${os}-${arch}.mcpb"
  (cd "$work/b" && zip -qr -X "$out/$name" manifest.json LICENSE server)
  sha="$(sha256sum "$out/$name" | cut -d' ' -f1)"
  packages="$(jq --arg id "https://github.com/$repo/releases/download/$tag/$name" --arg sha "$sha" \
    '. + [{registryType: "mcpb", identifier: $id, fileSha256: $sha, transport: {type: "stdio"}}]' <<<"$packages")"
done

jq -n --arg name "$server_name" --arg version "$version" --argjson packages "$packages" '{
  "$schema": "https://static.modelcontextprotocol.io/schemas/2025-12-11/server.schema.json",
  name: $name,
  title: "Agentic CRM",
  description: "Open-source, self-hosted CRM that AI sales and SDR agents run over MCP.",
  repository: { url: "https://github.com/criptogus/agentic-crm", source: "github" },
  websiteUrl: "https://github.com/criptogus/agentic-crm",
  version: $version,
  packages: $packages
}' > "$out/server.json"

echo "Built $(ls "$out"/*.mcpb | wc -l) bundles and $out/server.json"
