#!/usr/bin/env python3
"""Install the portable Hermes package without editing unrelated configuration."""
import argparse
import importlib.util
import json
import os
from pathlib import Path
import re
import shlex
import shutil
import subprocess
import sys
import tempfile
import uuid

TEMPLATE = Path(__file__).resolve().parent / 'plugin'


def install(args):
    workspace = Path(args.workspace).expanduser().resolve()
    home = Path(args.hermes_home).expanduser().resolve()
    if not re.fullmatch(r'[A-Za-z0-9][A-Za-z0-9._-]{0,63}', args.agent) or '..' in args.agent or args.agent in {'owner', 'worker', 'local-owner'}:
        raise ValueError('Choose an existing non-owner CRM agent ID.')
    connection = {'binary': str(workspace / 'bin' / ('crm.exe' if os.name == 'nt' else 'crm')),
                  'workspace': str(workspace), 'token_file': str(workspace / 'tokens' / (args.agent + '.token')),
                  'agent': args.agent}
    spec = importlib.util.spec_from_file_location('crm_hermes_bridge', TEMPLATE / 'bridge.py')
    bridge = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(bridge)
    bridge.command_for(connection)  # Check before writing anything to Hermes.
    target = home / 'plugins' / 'agentic-crm'
    enable = ['hermes', '-p', 'default', 'plugins', 'enable', 'agentic-crm']
    if args.dry_run:
        return {'status': 'preview', 'plugin': str(target), 'agent': args.agent, 'writes': False}
    target.parent.mkdir(parents=True, exist_ok=True)
    expected = {str(p.relative_to(TEMPLATE)): p.read_bytes() for p in TEMPLATE.rglob('*') if p.is_file() and '__pycache__' not in p.parts}
    expected['connection.json'] = (json.dumps(connection, indent=2) + '\n').encode()
    if target.is_symlink():
        raise ValueError('Refusing to replace a symlinked plugin directory.')
    existing = {str(p.relative_to(target)): p.read_bytes() for p in target.rglob('*') if p.is_file() and '__pycache__' not in p.parts} if target.is_dir() else None
    backup = None
    if existing != expected:
        if target.exists() and not args.replace:
            raise ValueError('Plugin already exists with different settings. Review it, then use --replace to keep a backup and replace it.')
        stage = Path(tempfile.mkdtemp(prefix='.agentic-crm-', dir=target.parent))
        try:
            stage.chmod(0o700)
            for name, content in expected.items():
                output = stage / name
                output.parent.mkdir(parents=True, exist_ok=True)
                output.write_bytes(content)
                output.chmod(0o600)
            if target.exists():
                backup = target.with_name('.agentic-crm.backup-' + uuid.uuid4().hex)
                target.rename(backup)
            try:
                stage.rename(target)
            except OSError:
                if backup is not None:
                    backup.rename(target)
                raise
        finally:
            if stage.exists():
                shutil.rmtree(stage)
    report = {'status': 'installed', 'plugin': str(target), 'agent': args.agent,
              'backup': str(backup) if backup else None,
              'next_step': 'HERMES_HOME=' + shlex.quote(str(home)) + ' ' + shlex.join(enable),
              'restart': 'Start a new Hermes session after enabling the plugin.',
              'runtime_validation': 'Run adapters/hermes/verify.py with the Hermes Python, explicit HERMES_HOME, --agent and --role. Check for a conflicting native server.'}
    if args.enable:
        if shutil.which('hermes') is None:
            report.update(status='installed_not_enabled', reason='Hermes executable not found; run next_step after installing Hermes.')
        else:
            outcome = subprocess.run(enable, env=dict(os.environ, HERMES_HOME=str(home)), capture_output=True, text=True, timeout=60)
            report['status'] = 'enabled' if outcome.returncode == 0 else 'installed_not_enabled'
            if outcome.returncode:
                report['reason'] = 'Hermes rejected enable; inspect it with hermes plugins list. Package remains installed.'
    return report


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--workspace', required=True)
    parser.add_argument('--agent', default='hermes')
    parser.add_argument('--hermes-home', default=os.environ.get('HERMES_HOME', str(Path.home() / '.hermes')))
    parser.add_argument('--dry-run', action='store_true')
    parser.add_argument('--replace', action='store_true')
    parser.add_argument('--enable', action='store_true')
    args = parser.parse_args()
    try:
        report = install(args)
        print(json.dumps(report))
        return 1 if report['status'] == 'installed_not_enabled' else 0
    except (OSError, ValueError, subprocess.TimeoutExpired) as exc:
        print(json.dumps({'status': 'error', 'message': str(exc)}))
        return 1


if __name__ == '__main__':
    sys.exit(main())
