#!/usr/bin/env python3
"""Check current Markdown MCP names against the Go registrations.

Registered tools come from register[...] calls in internal/agent/mcp.go, plus MCP
resource names declared there. Role presets (internal/agent/roles.go) that share
the crm_ prefix are not tools and are ignored. Only Git-tracked Markdown is
scanned; CHANGELOG.md, docs/releases/** (history) and the generated
docs/REFERENCE.md are excluded.
"""
import argparse
from pathlib import Path
import re
import subprocess
import sys

parser = argparse.ArgumentParser()
parser.add_argument('--root', type=Path, default=Path(__file__).resolve().parents[1])
root = parser.parse_args().root
source = (root / 'internal/agent/mcp.go').read_text(encoding='utf-8')
registered = set(re.findall(r'register\s*\[[^\]]+\]\s*\(\s*server\s*,\s*call\s*,\s*"(crm_\w+)"', source))
if not registered:
    sys.exit('No MCP registrations found')
# MCP resources (crm://schema, crm://playbooks) are readable by name too.
registered |= set(re.findall(r'URI:\s+"crm://[\w/]+",\s*\n\s*Name:\s+"(crm_\w+)"', source))
# Role presets such as crm_manager share the crm_ prefix but are not tools.
roles_src = (root / 'internal/agent/roles.go').read_text(encoding='utf-8')
roles = set(re.findall(r'Name:\s+"(crm_\w+)"', roles_src))
registered |= roles
# Match tool names at the start of inline code, optionally host-prefixed.
tool = re.compile(r'`(?:mcp__[\w-]+__)?(crm_[a-zA-Z0-9_]+)\b')
errors = []
tracked = subprocess.run(['git', '-C', str(root), 'ls-files', '-z', '--', '*.md'],
                         check=True, stdout=subprocess.PIPE).stdout
for name in tracked.split(b'\0'):
    if not name:
        continue
    rel = Path(name.decode('utf-8', 'surrogateescape'))
    path = root / rel
    if not path.is_file() or rel == Path('CHANGELOG.md') or rel == Path('docs/REFERENCE.md') or rel.parts[:2] == ('docs', 'releases'):
        continue
    for line_no, line in enumerate(path.read_text(encoding='utf-8').splitlines(), 1):
        for match in tool.finditer(line):
            if match.group(1) not in registered:
                errors.append(f'{rel}:{line_no}: unregistered MCP tool {match.group(1)}')
print('\n'.join(errors) if errors else 'Agent-facing MCP tool names: OK')
sys.exit(bool(errors))
