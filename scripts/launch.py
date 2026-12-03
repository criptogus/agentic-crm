#!/usr/bin/env python3
"""Launch a private CRM process using the native --token-file flag."""
from agent_ids import valid_agent_id

import argparse
import os
import pathlib

parser = argparse.ArgumentParser()
parser.add_argument('--workspace', required=True)
parser.add_argument('--agent', default='grokbot', help='Agent identity whose private token file to use')
parser.add_argument('command', choices=['mcp', 'work', 'call', 'serve'])
parser.add_argument('arguments', nargs=argparse.REMAINDER)
args = parser.parse_args()
if not valid_agent_id(args.agent):
    raise SystemExit("Invalid agent ID: use 1..64 ASCII letters, digits, underscore, hyphen or dot; start with a letter or digit.")
root = pathlib.Path(args.workspace).resolve()
token = root/'grokbot.token' if args.agent == 'grokbot' else root/'tokens'/f'{args.agent}.token'
binary = root/'bin/crm'
if args.command == 'serve':
    os.execv(str(binary), [str(binary), 'serve', '--workspace', str(root), *args.arguments])
os.execv(str(binary), [str(binary), args.command, '--workspace', str(root), '--token-file', str(token), *args.arguments])
