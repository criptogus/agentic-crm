#!/usr/bin/env python3
"""Export the CRM's payload-free usage report; never export the raw database."""
import argparse
import json
import os
import pathlib
import subprocess
import sys



def validate_report(result):
    if not isinstance(result, dict) or result.get('ok') is not True:
        raise ValueError('CRM rejected the report')
    report = result.get('data')
    required = {'rows', 'calls', 'failed_calls', 'adoption', 'window_start', 'window_end', 'truncated'}
    if not isinstance(report, dict) or not required.issubset(report):
        raise ValueError('CRM response is not a usage report')
    calls, failed = report['calls'], report['failed_calls']
    if type(calls) is not int or type(failed) is not int or not 0 <= failed <= calls:
        raise ValueError('Invalid usage counts')
    if type(report['truncated']) is not bool or not isinstance(report['rows'], list):
        raise ValueError('Invalid usage rows')
    if not isinstance(report['adoption'], list) or not all(
            isinstance(report[field], str) and report[field] for field in ('window_start', 'window_end')):
        raise ValueError('Missing usage metadata')
    total = errors = 0
    for row in report['rows']:
        if not isinstance(row, dict) or type(row.get('calls')) is not int or row['calls'] <= 0:
            raise ValueError('Invalid usage row count')
        if not isinstance(row.get('outcome'), str) or not row['outcome']:
            raise ValueError('Missing usage outcome')
        total += row['calls']
        if row['outcome'] != 'ok':
            errors += row['calls']
    if total != calls or errors != failed:
        raise ValueError('Inconsistent usage totals')
    return report


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--binary', required=True)
    source = parser.add_mutually_exclusive_group(required=True)
    source.add_argument('--workspace')
    source.add_argument('--remote')
    parser.add_argument('--token-file', required=True)
    parser.add_argument('--hours', type=int, default=24)
    parser.add_argument('--all', action='store_true', help='Requires audit:read')
    parser.add_argument('--output', required=True)
    args = parser.parse_args()
    if not 1 <= args.hours <= 720:
        parser.error('--hours must be 1..720')
    cmd = [args.binary, 'call', '--tool', 'crm_status', '--token-file', args.token_file]
    cmd += ['--remote', args.remote] if args.remote else ['--workspace', args.workspace]
    payload = {'section': 'usage', 'usage_hours': args.hours, 'usage_all': args.all,
               'output': {'max_bytes': 262144}}
    try:
        run = subprocess.run(cmd, input=json.dumps(payload), text=True, capture_output=True, timeout=60)
        result = json.loads(run.stdout)
        if run.returncode:
            raise ValueError('CRM rejected the report; check version, scope and metrics storage')
        report = validate_report(result)
        output = pathlib.Path(args.output)
        # Do not overwrite existing evidence or follow an output symlink.
        fd = os.open(output, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
        with os.fdopen(fd, 'w') as f:
            json.dump(report, f, indent=2)
            f.write('\n')
        state = 'partial' if report['truncated'] else 'collected' if report['calls'] else 'no_observations'
        print(json.dumps({'status': state, 'calls': report['calls'], 'failed_calls': report['failed_calls']}))
        return 0 if state == 'collected' else 2
    except (OSError, ValueError, KeyError, subprocess.TimeoutExpired):
        print('Usage export failed; verify the binary, scope, storage and a new writable output path. No raw logs were printed.', file=sys.stderr)
        return 1


if __name__ == '__main__':
    sys.exit(main())
