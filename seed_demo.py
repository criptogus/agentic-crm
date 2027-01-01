#!/usr/bin/env python3
"""Seeds the local demo workspace through the product's own agent tools (crm call).
Only synthetic fixtures from examples/second-brain (Ana Martins, Horizonte Labs)
and example.test addresses, like the repo's own e2e scripts. No real customer data."""
import json, subprocess, pathlib
ROOT = pathlib.Path(__file__).parent
WS = ROOT / 'demo-ws'
def call(agent, tool, args):
    p = subprocess.run([str(ROOT/'bin/crm'), 'call', '--workspace', str(WS),
        '--token-file', str(WS/'tokens'/f'{agent}.token'), '--tool', tool],
        input=json.dumps(args), capture_output=True, text=True, timeout=30)
    r = json.loads(p.stdout)
    print(agent, tool, r.get('ok'), str(r.get('error'))[:400] if not r.get('ok') else '')
    return r.get('data')
opps = [
  ('o1', 'Horizonte Labs: piloto de operações', 'proposal'),
  ('o2', 'Horizonte Labs: escopo do piloto', 'qualified'),
  ('o3', 'Horizonte Labs: segunda unidade', 'lead'),
]
ids = {}
for key, title, stage in opps:
    d = call('closer', 'crm_save_opportunity', {'key': key, 'opportunity': {'title': title, 'stage': stage, 'currency': 'BRL'}})
    ids[key] = (d or {}).get('value', d or {}).get('id') if isinstance(d, dict) else None
print(ids)
plan = {'opportunity_id': ids['o1'], 'channel': 'email', 'recipient': 'ana@example.test',
        'subject': 'Escopo do piloto de operações',
        'body': 'Oi, Ana. Como combinamos na reunião, segue o escopo do piloto de operações da Horizonte Labs para você revisar.'}
d = call('closer', 'crm_actions', {'op': 'plan', 'key': 'p1', 'plan': plan})
print(json.dumps(d, ensure_ascii=False)[:600])
