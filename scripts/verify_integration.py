#!/usr/bin/env python3
"""Validate an approved import, optionally apply with backup, then prove replay and parity."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import shutil
import sqlite3
import subprocess


def source_hashes(path):
    if path.is_symlink():
        raise ValueError('source symlinks are not supported')
    files = [path] if path.is_file() else sorted(path.rglob('*'))
    result = {}
    for item in files:
        if item.is_symlink():
            raise ValueError('source symlinks are not supported')
        if item.is_file():
            result[item.name if path.is_file() else item.relative_to(path).as_posix()] = hashlib.sha256(item.read_bytes()).hexdigest()
    if not result:
        raise ValueError('empty source')
    return result


def execute(binary, workspace, args, output, name):
    process = subprocess.run([str(binary), *args, '--workspace', str(workspace)],
                             text=True, capture_output=True, timeout=120)
    # Command diagnostics can contain source values: retain them only in the private run.
    (output / (name + '.log')).write_text(process.stdout + process.stderr)
    if process.returncode:
        raise ValueError(name + ' failed; inspect the private command log')
    result = json.loads(process.stdout)
    (output / (name + '.json')).write_text(json.dumps(result, indent=2) + '\n')
    return result


def verify(a, report):
    workspace = a.workspace.resolve()
    plan = json.loads(a.plan.read_text())
    source = plan['source']
    if not isinstance(source.get('namespace'), str) or not source['namespace'].strip():
        raise ValueError('an explicit stable source.namespace is required')
    if source['kind'] not in ('csv', 'markdown'):
        raise ValueError('source.kind must be csv or markdown')
    if source['kind'] == 'csv' and not source.get('id_column'):
        raise ValueError('CSV import requires an explicit stable id_column')
    source_path = Path(source['path']).expanduser()
    if not source_path.is_absolute():
        raise ValueError('use an absolute source.path to avoid ambiguous plan resolution')
    if source_path.is_symlink():
        raise ValueError('source symlinks are not supported')
    source_path = source_path.resolve()
    output = a.output_dir.resolve()
    if output == workspace or workspace in output.parents or source_path == output or source_path in output.parents:
        raise ValueError('output directory must be separate from workspace and source')
    if not (workspace / 'crm.db').is_file() or not (workspace / 'config.json').is_file():
        raise ValueError('initialize the workspace explicitly before verification')
    before = source_hashes(source_path)
    doctor = execute(a.binary, workspace, ['doctor'], output, 'doctor')
    if not doctor.get('entities') or doctor.get('issues'):
        raise ValueError('doctor must find entities and no source parse issues')
    report['checks'].append('nonempty doctor without parse issues')
    pinned = output / ('source.csv' if source['kind'] == 'csv' else 'source')
    if source['kind'] == 'csv':
        shutil.copyfile(source_path, pinned)
    else:
        shutil.copytree(source_path, pinned, symlinks=True)
    # Validate the copied bytes too; source updates during copying must not be accepted.
    copied = source_hashes(pinned)
    if source['kind'] == 'csv':
        copied = {source_path.name: next(iter(copied.values()))}
    if before != copied or before != source_hashes(source_path):
        raise ValueError('source changed during snapshot; retry from reviewed state')
    source['path'] = str(pinned)
    private_plan = output / 'plan.json'
    private_plan.write_text(json.dumps(plan, indent=2) + '\n')
    (output / 'source-hashes.json').write_text(json.dumps(before, indent=2) + '\n')
    args = ['import', '--plan', str(private_plan)]
    dry = execute(a.binary, workspace, args, output, 'dry-run')
    if not dry['records'] or dry['failed']:
        raise ValueError('nonempty error-free dry run required')
    report['records'] = dry['records']
    report['checks'].append('pinned source and error-free dry run')
    if a.apply:
        backup = output / 'backup'
        backup.mkdir(mode=0o700)
        with sqlite3.connect((workspace / 'crm.db').as_uri() + '?mode=rw', uri=True) as src:
            src.execute('PRAGMA query_only=ON')
            with sqlite3.connect(backup / 'crm.db') as dst:
                src.backup(dst)
                if dst.execute('PRAGMA integrity_check').fetchone()[0] != 'ok':
                    raise ValueError('backup integrity check failed')
        for name in ('config.json', 'policy.json'):
            if (workspace / name).exists():
                shutil.copyfile(workspace / name, backup / name)
        report['checks'].append('consistent SQLite backup and configuration copy')
        report['applied'] = None  # A failed command can have partially applied records.
        applied = execute(a.binary, workspace, args + ['--apply'], output, 'apply')
        report['applied'] = True
        if applied['failed'] or applied['records'] != dry['records']:
            raise ValueError('apply incomplete; inspect backup and report, do not blindly restore')
        replay = execute(a.binary, workspace, args + ['--apply'], output, 'replay')
        if replay['failed'] or replay['create'] or replay['update'] or replay['unchanged'] != dry['records']:
            raise ValueError('idempotent replay failed')
        report['checks'].append('applied replay changes no records')
    shadow = execute(a.binary, workspace, ['shadow-report', '--plan', str(private_plan)], output, 'shadow')
    report['divergent'] = shadow['divergent']
    if shadow['divergent'] or shadow['matching'] != dry['records']:
        raise ValueError('source and CRM differ; review dry run before opting into --apply')
    if source_hashes(source_path) != before:
        raise ValueError('original source changed during verification; acceptance withheld')
    report['checks'].extend(['all source records match CRM', 'original source hashes unchanged'])


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument('--binary', type=Path, required=True)
    p.add_argument('--workspace', type=Path, required=True)
    p.add_argument('--plan', type=Path, required=True)
    p.add_argument('--output-dir', type=Path, required=True, help='new private directory outside source/workspace')
    p.add_argument('--apply', action='store_true', help='explicit owner authorization to import mapped values')
    a = p.parse_args()
    a.binary = a.binary.resolve()
    # Never truncate an existing result, source, symlink or database.
    os.umask(0o077)
    try:
        source = Path(json.loads(a.plan.read_text())['source']['path']).expanduser().resolve()
        out = a.output_dir.resolve()
        workspace = a.workspace.resolve()
        if out == workspace or workspace in out.parents or source == out or source in out.parents:
            raise ValueError('output overlaps source or workspace')
        a.output_dir.mkdir(mode=0o700, parents=False, exist_ok=False)
    except (OSError, ValueError, KeyError, TypeError):
        print(json.dumps({'ok': False, 'error': 'output-dir must be a new directory under an existing private parent'}))
        return 1
    report = {'ok': False, 'applied': False, 'checks': []}
    try:
        verify(a, report)
        report['ok'] = True
    except (OSError, ValueError, KeyError, TypeError, sqlite3.Error, subprocess.SubprocessError) as exc:
        report['error'] = type(exc).__name__
        report['recovery'] = str(exc)
    (a.output_dir / 'report.json').write_text(json.dumps(report, indent=2) + '\n')
    print(json.dumps({k: report[k] for k in ('ok', 'applied')}))
    return 0 if report['ok'] else 1


if __name__ == '__main__':
    raise SystemExit(main())
