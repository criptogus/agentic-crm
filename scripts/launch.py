#!/usr/bin/env python3
"""Launch a private CRM process without exposing its agent token in arguments."""
from agent_ids import valid_agent_id

import argparse
import os
import pathlib
import sys

parser = argparse.ArgumentParser()
parser.add_argument('--workspace', required=True)
parser.add_argument('--agent', default='grokbot', help='Agent identity whose private token to use')
parser.add_argument('command', choices=['mcp', 'work', 'call', 'serve'])
parser.add_argument('arguments', nargs=argparse.REMAINDER)
args = parser.parse_args()
if not valid_agent_id(args.agent):
    raise SystemExit("Invalid agent ID: use 1..64 ASCII letters, digits, underscore, hyphen or dot; start with a letter or digit.")
root = pathlib.Path(args.workspace).resolve()
token = root/'grokbot.token' if args.agent == 'grokbot' else root/'tokens'/f'{args.agent}.token'
if token.stat().st_mode & 0o077:
    raise SystemExit('Token file must be private (mode 0600).')
os.environ['CRM_AGENT_TOKEN'] = token.read_text().strip()
if not os.environ['CRM_AGENT_TOKEN']:
    raise SystemExit('Agent token is empty.')
binary = root/'bin/crm'
os.execv(str(binary), [str(binary), args.command, '--workspace', str(root), *args.arguments])
