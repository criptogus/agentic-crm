#!/usr/bin/env python3
"""Compatibility wrapper around `crm setup`."""
import argparse
import pathlib
import subprocess
import sys
import tempfile

parser = argparse.ArgumentParser()
parser.add_argument('--workspace', required=True)
parser.add_argument('--profile', choices=['core', 'agent-full'], default='core')
parser.add_argument('--mode', choices=['approval', 'autonomous'], default='approval')
parser.add_argument('--language', choices=['en', 'pt-BR'], default='en')
parser.add_argument('--brain-config', default='')
parser.add_argument('--native-tasks', action='store_true')
parser.add_argument('--binary', default='')
parser.add_argument('--worker-interval', default='60s')
parser.add_argument('--agents', default='')
parser.add_argument('--wake-url', default='')
parser.add_argument('--wake-cooldown-seconds', type=int, default=900)
parser.add_argument('--backup-dir', default='')
parser.add_argument('--backup-recipient', default='')
parser.add_argument('--backup-interval-hours', type=int, default=24)
parser.add_argument('--no-worker', action='store_true')
args = parser.parse_args()

repo = pathlib.Path(__file__).resolve().parents[1]

def invoke(binary_path: str) -> int:
    cmd = [binary_path, 'setup', '--workspace', args.workspace, '--profile', args.profile, '--mode', args.mode, '--language', args.language, '--worker-interval', args.worker_interval,
           '--wake-cooldown-seconds', str(args.wake_cooldown_seconds),
           '--backup-interval-hours', str(args.backup_interval_hours)]
    if args.brain_config:
        cmd += ['--brain-config', args.brain_config]
    if args.native_tasks:
        cmd.append('--native-tasks')
    if args.agents:
        cmd += ['--agents', args.agents]
    if args.wake_url:
        cmd += ['--wake-url', args.wake_url]
    if args.backup_dir:
        cmd += ['--backup-dir', args.backup_dir]
    if args.backup_recipient:
        cmd += ['--backup-recipient', args.backup_recipient]
    if args.no_worker:
        cmd.append('--no-worker')
    return subprocess.run(cmd).returncode

if args.binary:
    sys.exit(invoke(str(pathlib.Path(args.binary).resolve())))

with tempfile.TemporaryDirectory(prefix='crm-bootstrap-build-') as tmp:
    built = str(pathlib.Path(tmp) / 'crm')
    subprocess.run(['go', 'build', '-trimpath', '-o', built, './cmd/crm'], cwd=repo, check=True)
    sys.exit(invoke(built))
