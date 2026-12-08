#!/usr/bin/env python3
"""Reject personal home paths in Git-tracked text files."""
import argparse
from pathlib import Path
import re
import subprocess
import sys

parser = argparse.ArgumentParser()
parser.add_argument('--root', type=Path, default=Path(__file__).resolve().parents[1])
root = parser.parse_args().root
tracked = subprocess.run(['git', '-C', str(root), 'ls-files', '-z'], check=True, stdout=subprocess.PIPE).stdout
# Do not treat URL path segments or longer filesystem paths as home roots.
pattern = re.compile(r'(?<![\w/.:~-])(?:/(?:Users|home)/(?P<unix><[^>]+>|[^/\s\x00"\'`<>\\]+)|[A-Za-z]:\\Users\\(?P<win><[^>]+>|[^\\/\s\x00"\'`<>]+))', re.IGNORECASE)
placeholders = {'you', 'user', 'username', 'example', '<name>', '<user>', '<username>'}
errors = []
for name in tracked.split(b'\0'):
    if not name:
        continue
    path = root / name.decode('utf-8', 'surrogateescape')
    try:
        data = path.read_bytes()
    except FileNotFoundError:
        continue
    if b'\0' in data:
        continue
    try:
        content = data.decode('utf-8')
    except UnicodeDecodeError:
        continue
    for line_no, line in enumerate(content.splitlines(), 1):
        for match in pattern.finditer(line):
            person = match.group('unix') or match.group('win')
            if person.rstrip('.,;:)]}').lower() not in placeholders:
                errors.append(f'{path.relative_to(root)}:{line_no}: personal home path')
print('\n'.join(errors) if errors else 'Tracked personal paths: OK')
sys.exit(bool(errors))
