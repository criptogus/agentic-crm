#!/usr/bin/env python3
"""Launch the real CRM MCP server. No model, shell or duplicate tool registry."""
import json
import os
from pathlib import Path
import stat
import subprocess
import sys


def command_for(connection):
    if set(connection) != {'binary', 'workspace', 'token_file', 'agent'}:
        raise ValueError('Invalid CRM connection settings; reinstall the plugin.')
    for key in ('binary', 'workspace', 'token_file'):
        if not isinstance(connection[key], str) or not Path(connection[key]).is_absolute():
            raise ValueError('CRM connection paths must be absolute.')
    binary, workspace, token = (Path(connection[k]) for k in ('binary', 'workspace', 'token_file'))
    if not binary.is_file() or not os.access(binary, os.X_OK) or not workspace.is_dir():
        raise ValueError('CRM binary or workspace is unavailable.')
    if not token.is_file() or (os.name != 'nt' and stat.S_IMODE(token.stat().st_mode) & 0o077):
        raise ValueError('CRM agent token must exist and be private (0600).')
    if token.resolve().name in {'owner.token', 'worker.token'}:
        raise ValueError('Owner and worker credentials cannot be used by this plugin.')
    # Verify the effective identity, including renamed owner tokens. Never print tokens.
    result = subprocess.run(
        [str(binary), 'call', '--workspace', str(workspace), '--token-file', str(token), '--tool', 'crm_status'],
        input='{"section":"whoami"}', capture_output=True, text=True, timeout=20)
    try:
        reply = json.loads(result.stdout)
        identity = reply['data']
    except (ValueError, KeyError, TypeError):
        raise ValueError('CRM identity check failed; verify the issued agent credential.') from None
    if result.returncode or not reply.get('ok') or identity.get('actor') != connection['agent']:
        raise ValueError('CRM identity does not match the requested agent.')
    if identity.get('role') in {'approver', 'worker'}:
        raise ValueError('Use an agent identity, never an owner approver or worker credential.')
    return [str(binary), 'mcp', '--workspace', str(workspace), '--token-file', str(token)]


def main():
    try:
        settings = Path(__file__).resolve().with_name('connection.json')
        command = command_for(json.loads(settings.read_text()))
        os.execv(command[0], command)
    except (OSError, ValueError, subprocess.TimeoutExpired):
        print('agentic-crm: connection check failed. Reinstall with a valid agent identity; keep owner credentials out of Hermes.', file=sys.stderr)
        return 1


if __name__ == '__main__':
    sys.exit(main())
