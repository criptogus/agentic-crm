#!/usr/bin/env python3
"""Read pinned second-brain files; audit readiness or import explicit economics evidence.

No discovery of private content, Markdown interpretation, financial inference or
writes to the source. Exit 0: nonempty prepared/imported batch; 2: data gaps;
1: invalid input, source/CRM failure or incomplete batch. Output is private.
"""
import argparse
import base64
import hashlib
import json
import os
from pathlib import Path, PurePosixPath
import re
import subprocess
import sys
import urllib.parse

MAX_BYTES = 1048576


def run_json(command, payload=None):
    p = subprocess.run(command, input=None if payload is None else json.dumps(payload),
                       capture_output=True, text=True, timeout=60)
    if p.returncode:
        raise ValueError('source or CRM command failed')
    return json.loads(p.stdout)


def pointer(document, path):
    if path == '':
        return document
    if not isinstance(path, str) or not path.startswith('/'):
        raise ValueError('JSON pointer required')
    for part in path[1:].split('/'):
        if re.search(r'~(?![01])', part):
            raise ValueError('invalid JSON pointer escape')
        part = part.replace('~1', '/').replace('~0', '~')
        if isinstance(document, list):
            if not re.fullmatch(r'0|[1-9][0-9]*', part):
                raise ValueError('canonical JSON array index required')
            document = document[int(part)]
        elif isinstance(document, dict):
            document = document[part]
        else:
            raise ValueError('JSON pointer traverses a scalar')
    return document


def verify_revision(manifest, local_root=None):
    revision = manifest['revision']
    if local_root:
        result = subprocess.run(['git', '-C', str(local_root), 'cat-file', '-t', revision],
                                capture_output=True, text=True, timeout=60)
        if result.returncode or result.stdout.strip() != 'commit':
            raise ValueError('revision must identify a Git commit, not a tree or tag')
    else:
        result = run_json(['gh', 'api', 'repos/'+manifest['repository']+'/git/commits/'+revision])
        if result.get('sha') != revision:
            raise ValueError('GitHub commit provenance mismatch')


def read_source(manifest, path, local_root=None):
    revision = manifest['revision']
    if local_root:
        p = subprocess.run(['git', '-C', str(local_root), 'show', revision+':'+path],
                           capture_output=True, timeout=60)
        if p.returncode:
            raise ValueError('pinned local source unavailable')
        data = p.stdout
    else:
        url = 'repos/'+manifest['repository']+'/contents/'+urllib.parse.quote(path, safe='/')+'?ref='+revision
        result = run_json(['gh', 'api', url])
        if result.get('type') != 'file' or result.get('encoding') != 'base64' or result.get('size', MAX_BYTES+1) > MAX_BYTES:
            raise ValueError('expected bounded GitHub file')
        data = base64.b64decode(result['content'].replace('\n', ''), validate=True)
    if not 0 < len(data) <= MAX_BYTES:
        raise ValueError('empty or oversized source')
    return data


def prepare(manifest, reader):
    if manifest.get('schema_version') != 1 or not re.fullmatch(r'[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+', manifest.get('repository', '')):
        raise ValueError('schema_version 1 and owner/repository required')
    if not re.fullmatch(r'[a-f0-9]{40}', manifest.get('revision', '')):
        raise ValueError('immutable 40-character Git commit required')
    documents = manifest.get('documents')
    if not isinstance(documents, list) or not 1 <= len(documents) <= 1000:
        raise ValueError('nonempty explicit document list required (maximum 1000)')
    rows, commands, seen = [], [], set()
    for entry in documents:
        path = entry['path']
        pure = PurePosixPath(path)
        if not isinstance(path, str) or pure.is_absolute() or '..' in pure.parts or str(pure) != path or any(ord(c) < 32 for c in path):
            raise ValueError('canonical relative source path required')
        if path in seen:
            raise ValueError('duplicate source path')
        seen.add(path)
        data = reader(path)
        row = {'path': path, 'sha256': hashlib.sha256(data).hexdigest(), 'status': 'data_gaps'}
        if entry.get('mode') == 'audit_markdown':
            # Keys are inventory evidence only. Presence is never a declaration
            # of completeness or proof of payment, acquisition or realized margin.
            text = data.decode('utf-8')
            header = text.split('\n---', 1)[0] if text.startswith('---\n') else ''
            present = set(re.findall(r'^([A-Za-z_][A-Za-z0-9_-]*):', header, re.M))
            fields = entry.get('required_fields')
            if not isinstance(fields, list) or not fields or not all(isinstance(f, str) and re.fullmatch(r'[A-Za-z_][A-Za-z0-9_-]*', f) for f in fields):
                raise ValueError('explicit required scalar field names required for audit')
            row['missing_fields'] = sorted(set(fields)-present)
            row['note'] = 'Inventory only; requires an authoritative structured financial export and independent controls.'
        elif entry.get('mode') == 'evidence_json':
            evidence = pointer(json.loads(data), entry.get('pointer', ''))
            if not isinstance(evidence, dict) or set(evidence) not in ({'cac'}, {'ltv'}):
                raise ValueError('selected object must contain exactly cac or ltv; source provenance is assigned by adapter')
            kind = next(iter(evidence))
            body = evidence[kind]
            flags = ['complete', 'first_ever_only'] if kind == 'cac' else ['complete', 'disjoint_customers', 'feature_known_at_acquisition']
            if not isinstance(body, dict) or any(body.get(flag) is not True for flag in flags):
                row['missing_declarations'] = flags
            else:
                source = json.dumps([manifest['repository'], path, entry.get('pointer', '')], separators=(',', ':'))
                source_ref = 'git:'+hashlib.sha256(source.encode()).hexdigest()
                value = dict(evidence, source_ref=source_ref, revision=manifest['revision'])
                key = 'source:'+hashlib.sha256(json.dumps(value, sort_keys=True, separators=(',', ':')).encode()).hexdigest()
                commands.append({'tool': 'crm_marketing', 'input': {'op': 'economics_evidence', 'key': key, 'evidence': value}})
                row['status'] = 'prepared'
                row['source_ref'] = source_ref
                row['note'] = 'CRM validation still required; declarations are exporter assertions, not provider confirmation.'
        else:
            raise ValueError('mode must be audit_markdown or evidence_json')
        rows.append(row)
    gaps = sum(row['status'] != 'prepared' for row in rows)
    return {'schema_version': 1, 'revision': manifest['revision'], 'status': 'data_gaps' if gaps else 'prepared',
            'documents': rows, 'document_count': len(rows), 'gap_count': gaps, 'commands': commands, 'receipts': []}


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument('--manifest', required=True)
    p.add_argument('--local-root', help='Read Git objects from an existing local checkout instead of GitHub')
    p.add_argument('--output', required=True, help='New private report outside the public repository')
    p.add_argument('--apply', action='store_true', help='Import explicit JSON evidence using CRM authorization; never edits the brain')
    p.add_argument('--binary'); p.add_argument('--workspace'); p.add_argument('--token-file')
    args = p.parse_args()
    if args.apply and not all((args.binary, args.workspace, args.token_file)):
        p.error('--apply requires --binary, --workspace and --token-file')
    fd = None
    try:
        # Reserve before side effects; never follow a symlink or overwrite evidence.
        fd = os.open(args.output, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
        manifest = json.loads(Path(args.manifest).read_text())
        verified = False
        def reader(path):
            nonlocal verified
            if not verified:
                verify_revision(manifest, args.local_root)
                verified = True
            return read_source(manifest, path, args.local_root)
        report = prepare(manifest, reader)
        if args.apply and report['status'] == 'prepared':
            report['status'] = 'importing'
            try:
                for command in report['commands']:
                    result = run_json([args.binary, 'call', '--workspace', args.workspace, '--token-file', args.token_file,
                                       '--tool', command['tool']], command['input'])
                    if result.get('ok') is not True or not result.get('data', {}).get('value', {}).get('id'):
                        raise ValueError('CRM rejected import')
                    report['receipts'].append(result['data']['value'])
                report['status'] = 'imported'
            except (OSError, ValueError, subprocess.TimeoutExpired):
                report['status'] = 'incomplete_import'
                report['note'] = 'Batch is resumable using identical commands and keys. Prior successful imports remain committed.'
        with os.fdopen(fd, 'w') as f:
            fd = None
            json.dump(report, f, indent=2); f.write('\n')
        print(json.dumps({k: report[k] for k in ('status', 'document_count', 'gap_count')}))
        return 2 if report['status'] == 'data_gaps' else 1 if report['status'] == 'incomplete_import' else 0
    except (OSError, ValueError, KeyError, TypeError, IndexError, subprocess.TimeoutExpired):
        if fd is not None:
            with os.fdopen(fd, 'w') as f:
                json.dump({'status': 'failed', 'note': 'Verify manifest, pinned source access, explicit field mapping and CRM authorization.'}, f)
        print('Source integration failed. No private source content or command diagnostics were printed.', file=sys.stderr)
        return 1


if __name__ == '__main__':
    sys.exit(main())
