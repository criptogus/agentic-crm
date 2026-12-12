#!/usr/bin/env python3
"""Batch synthetic sales benchmarks. Reject skipped or partial runs."""
import argparse
import json
import os
from pathlib import Path
import re
import subprocess
import sys

parser = argparse.ArgumentParser()
parser.add_argument('--output', type=Path, default=Path('artifacts/sales-scale.json'))
args = parser.parse_args()
run = subprocess.run(['go', 'test', '-p', '1', './internal/crm', './internal/agent',
                      '-run', '^Test(Offer|Decision)Scale$', '-v', '-count=1'],
                     cwd=Path(__file__).resolve().parents[1], env=dict(os.environ, CRM_SCALE='1'),
                     stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True)
if run.returncode:
    sys.exit(run.stdout)
rows = []
for size in (10000, 100000, 1000000):
    offers = re.findall(rf'rows={size} ordered_offers_ms=([0-9.]+)', run.stdout)
    if len(offers) != 1 or float(offers[0]) <= 0:
        sys.exit(f'Invalid offer benchmark at {size}')
    row = {'opportunities': size, 'ordered_offers_ms': float(offers[0])}
    for op in ('decisions', 'record_decision'):
        timings = re.findall(rf'rows={size} op={op} samples=30 p50_us=(\d+) p95_us=(\d+)', run.stdout)
        if len(timings) != 1:
            sys.exit(f'Missing or duplicate {op} at {size}')
        median, high = map(int, timings[0])
        if not 0 < median <= high:
            sys.exit(f'Invalid percentiles for {op} at {size}')
        row[op] = {'samples': 30, 'p50_us': median, 'p95_us': high}
    rows.append(row)
report = json.dumps({'synthetic': True, 'transport': 'in-process', 'rows': rows}, indent=2)
args.output.parent.mkdir(parents=True, exist_ok=True)
args.output.write_text(report + '\n')
print(report)
