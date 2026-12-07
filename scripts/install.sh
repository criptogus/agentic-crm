#!/bin/sh
# Agentic CRM installer: downloads the released binary for this computer,
# verifies its checksum and runs `crm setup`. No Go toolchain or git needed.
#
#   curl -fsSL https://raw.githubusercontent.com/criptogus/agentic-crm/main/scripts/install.sh \
#     | sh -s -- --workspace "$HOME/agentic-crm" --mode approval --language pt-BR
#
# Every argument is passed to `crm setup`. Set CRM_VERSION=v0.19.0 to pin a
# release, or CRM_INSTALL_ONLY=1 to download without running setup.
set -eu

repo="criptogus/agentic-crm"
dest="${CRM_INSTALL_DIR:-$HOME/.local/share/agentic-crm-release}"
base="${CRM_DOWNLOAD_BASE:-https://github.com/$repo/releases/download}"

say() { printf '%s\n' "agentic-crm: $*" >&2; }
fail() { say "$*"; exit 1; }
need() { command -v "$1" >/dev/null 2>&1 || fail "missing required command: $1"; }

need uname; need tar
if command -v curl >/dev/null 2>&1; then
  fetch() { curl -fsSL --retry 3 -o "$2" "$1"; }
  fetch_text() { curl -fsSL --retry 3 "$1"; }
elif command -v wget >/dev/null 2>&1; then
  fetch() { wget -q -O "$2" "$1"; }
  fetch_text() { wget -q -O - "$1"; }
else
  fail "curl or wget is required"
fi

case "$(uname -s)" in
  Linux) os=linux ;;
  Darwin) os=darwin ;;
  *) fail "unsupported system $(uname -s); on Windows download the .zip from https://github.com/$repo/releases" ;;
esac
case "$(uname -m)" in
  x86_64|amd64) arch=amd64 ;;
  arm64|aarch64) arch=arm64 ;;
  *) fail "unsupported processor $(uname -m)" ;;
esac

version="${CRM_VERSION:-}"
if [ -z "$version" ]; then
  version=$(fetch_text "https://api.github.com/repos/$repo/releases/latest" | sed -n 's/.*"tag_name": *"\([^"]*\)".*/\1/p' | head -n 1)
fi
case "$version" in
  v[0-9]*) ;;
  *) fail "no published release found; see https://github.com/$repo#quickstart to build from source" ;;
esac

name="crm-$version-$os-$arch"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT INT TERM
say "downloading $name"
fetch "$base/$version/$name.tar.gz" "$tmp/$name.tar.gz"
fetch "$base/$version/SHA256SUMS" "$tmp/SHA256SUMS"

expected=$(awk -v f="$name.tar.gz" '$2 == f {print $1}' "$tmp/SHA256SUMS")
[ -n "$expected" ] || fail "checksum for $name.tar.gz not listed in SHA256SUMS"
if command -v sha256sum >/dev/null 2>&1; then
  actual=$(sha256sum "$tmp/$name.tar.gz" | awk '{print $1}')
else
  actual=$(shasum -a 256 "$tmp/$name.tar.gz" | awk '{print $1}')
fi
[ "$expected" = "$actual" ] || fail "checksum mismatch for $name.tar.gz; nothing was installed"

mkdir -p "$dest/$version"
tar --no-same-owner -xzf "$tmp/$name.tar.gz" -C "$tmp"
cp "$tmp/$name/crm" "$dest/$version/crm"
chmod 0755 "$dest/$version/crm"
say "installed $dest/$version/crm (checksum verified)"

if [ "${CRM_INSTALL_ONLY:-}" = "1" ] || [ "$#" -eq 0 ]; then
  say "next: $dest/$version/crm setup --workspace DIR [--profile core|agent-full] [--mode approval|autonomous] [--language en|pt-BR]"
  exit 0
fi
exec "$dest/$version/crm" setup "$@"
