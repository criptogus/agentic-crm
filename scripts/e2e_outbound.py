#!/usr/bin/env python3
"""Synthetic real-binary outbound guards through CLI, stdio MCP and loopback HTTP."""
import hashlib
import json
import os
import pathlib
import selectors
import socket
import subprocess
import sys
import tempfile
import time
import urllib.error
import urllib.request

binary = str(pathlib.Path(sys.argv[1]).resolve())
checks = []
with tempfile.TemporaryDirectory(prefix='crm-outbound-e2e-') as tmp:
    ws = pathlib.Path(tmp) / 'workspace'
    subprocess.run([binary, 'init', '--workspace', str(ws)], check=True, capture_output=True)
    config_path = ws / 'config.json'
    config = json.loads(config_path.read_text())
    config.setdefault('execution', {})['auto_approve'] = ['*']
    config['modules'] = {'learning': True, 'revenue': True, 'marketing': True}
    config_path.write_text(json.dumps(config))
    tokens = {name: 'synthetic-outbound-' + name for name in ('north', 'south')}
    policy = {'principals': [{'id': name, 'role': 'sales', 'person': name,
        'team': name, 'visibility': 'own', 'scopes': {},
        'token_sha256': hashlib.sha256(token.encode()).hexdigest()}
        for name, token in tokens.items()]}
    (ws / 'policy.json').write_text(json.dumps(policy))

    def cli(actor, tool, args):
        p = subprocess.run([binary, 'call', '--workspace', str(ws), '--tool', tool],
            input=json.dumps(args), text=True, capture_output=True, timeout=20,
            env=dict(os.environ, CRM_AGENT_TOKEN=tokens[actor]))
        result = json.loads(p.stdout)
        assert (p.returncode == 0) == result['ok'], (result, p.stderr)
        return result

    def ok(result):
        assert result['ok'], result
        return result['data']

    def denied(result, code=None):
        assert not result['ok'] and result.get('error', {}).get('code'), result
        if code:
            assert result['error']['code'] == code, result

    def seed(actor):
        deal = ok(cli(actor, 'crm_save_opportunity', {'key': 'seed-deal', 'opportunity': {
            'title': 'Synthetic ' + actor, 'stage': 'lead', 'currency': 'USD'}}))['value']
        action = ok(cli(actor, 'crm_actions', {'op': 'plan', 'key': 'seed-action', 'plan': {
            'opportunity_id': deal['id'], 'channel': 'email', 'recipient': actor + '@example.test',
            'body': 'Synthetic outbound fixture'}}))['value']
        ok(cli(actor, 'crm_actions', {'op': 'dispatch', 'key': 'seed-dispatch', 'dispatch': {
            'action_id': action['id'], 'payload_hash': action['payload_hash']}}))
        source = ok(cli(actor, 'crm_sources', {'op': 'record', 'key': 'seed-source', 'source': {
            'kind': 'meeting', 'external_ref': 'synthetic-' + actor, 'opportunity_id': deal['id'],
            'occurred_at': '2026-12-01T10:00:00Z', 'visibility': 'private',
            'text': 'Customer: We need a dated next step.'}}))['value']
        return deal, action, source

    south, hidden_action, hidden_source = seed('south')
    north, own_action, own_source = seed('north')

    def journey(label, call):
        def invoke(tool, args):
            args = dict(args)
            if 'key' in args:
                args['key'] = label + '-' + args['key']
            return call(tool, args)
        denied(invoke('crm_contacts', {'op': 'takeover', 'key': 'hidden-takeover',
            'takeover': {'opportunity_id': south['id'], 'release': True}}), 'not_found')
        denied(invoke('crm_learning', {'op': 'record_response', 'key': 'hidden-response',
            'response': {'action_id': hidden_action['id'], 'kind': 'optout'}}), 'not_found')
        denied(invoke('crm_learning', {'op': 'review', 'key': 'hidden-review', 'review': {
            'source_id': hidden_source['id'], 'scores': [{'criterion': 'pain_identified', 'score': 0}]}}), 'not_found')
        checks.append(label + ': cross-owner takeover, response and review denied')

        denied(invoke('crm_learning', {'op': 'record_response', 'key': 'future-response',
            'response': {'action_id': own_action['id'], 'kind': 'reply', 'at': '2099-01-01T00:00:00Z'}}))
        checks.append(label + ': future reply rejected')

        exp = ok(invoke('crm_learning', {'op': 'experiment', 'key': 'experiment', 'experiment': {
            'name': 'Synthetic ' + label, 'hypothesis': 'Synthetic variant comparison', 'variants': ['a', 'b'], 'metric': 'reply'}}))['value']
        recipient = label + '-experiment@example.test'
        assignment = ok(invoke('crm_learning', {'op': 'assign', 'key': 'assign', 'assign': {
            'experiment_id': exp['id'], 'recipient': recipient}}))['value']
        again = ok(invoke('crm_learning', {'op': 'assign', 'key': 'assign-again', 'assign': {
            'experiment_id': exp['id'], 'recipient': recipient.upper()}}))['value']
        assert again['variant'] == assignment['variant'], (assignment, again)
        plan = {'opportunity_id': north['id'], 'channel': 'email', 'recipient': recipient,
            'body': 'Synthetic experiment', 'tags': dict(assignment['tags'])}
        forged = dict(plan, tags=dict(plan['tags'], variant='b' if assignment['variant'] == 'a' else 'a'))
        denied(invoke('crm_actions', {'op': 'plan', 'key': 'forged-variant', 'plan': forged}))
        accepted = ok(invoke('crm_actions', {'op': 'plan', 'key': 'assigned-variant', 'plan': plan}))['value']
        ok(invoke('crm_actions', {'op': 'dispatch', 'key': 'assigned-dispatch', 'dispatch': {
            'action_id': accepted['id'], 'payload_hash': accepted['payload_hash']}}))
        checks.append(label + ': forged variant denied; sticky CRM assignment planned and dispatched')

        meeting = {'opportunity_id': north['id'], 'channel': 'meeting',
            'recipient': label + '-meeting@example.test', 'body': 'Synthetic invitation'}
        pending = ok(invoke('crm_actions', {'op': 'plan', 'key': 'pending-meeting', 'plan': meeting}))['value']
        ok(invoke('crm_contacts', {'op': 'takeover', 'key': 'takeover',
            'takeover': {'opportunity_id': north['id'], 'person': 'Synthetic human'}}))
        denied(invoke('crm_actions', {'op': 'plan', 'key': 'takeover-meeting', 'plan': meeting}), 'human_takeover')
        denied(invoke('crm_actions', {'op': 'dispatch', 'key': 'takeover-dispatch', 'dispatch': {
            'action_id': pending['id'], 'payload_hash': pending['payload_hash']}}), 'human_takeover')
        ok(invoke('crm_contacts', {'op': 'takeover', 'key': 'release',
            'takeover': {'opportunity_id': north['id'], 'release': True}}))
        ok(invoke('crm_contacts', {'op': 'optout', 'key': 'optout', 'optout': {'recipient': meeting['recipient']}}))
        denied(invoke('crm_actions', {'op': 'plan', 'key': 'optout-meeting', 'plan': meeting}), 'opted_out')
        denied(invoke('crm_actions', {'op': 'dispatch', 'key': 'optout-dispatch', 'dispatch': {
            'action_id': pending['id'], 'payload_hash': pending['payload_hash']}}))
        checks.append(label + ': meeting plan/dispatch blocked by takeover and opt-out')

    journey('CLI', lambda tool, args: cli('north', tool, args))
    mcp = subprocess.Popen([binary, 'mcp', '--workspace', str(ws)], stdin=subprocess.PIPE,
        stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True, bufsize=1,
        env=dict(os.environ, CRM_AGENT_TOKEN=tokens['north']))
    selector = selectors.DefaultSelector()
    selector.register(mcp.stdout, selectors.EVENT_READ)
    counter = 0
    def request(method, params):
        global counter
        counter += 1
        mcp.stdin.write(json.dumps({'jsonrpc': '2.0', 'id': counter, 'method': method, 'params': params}) + '\n')
        mcp.stdin.flush()
        deadline = time.monotonic() + 15
        while time.monotonic() < deadline:
            assert selector.select(max(0, deadline - time.monotonic())), 'MCP timeout'
            line = mcp.stdout.readline()
            assert line, 'MCP exited'
            result = json.loads(line)
            if result.get('id') == counter:
                assert 'error' not in result, result
                return result['result']
        raise AssertionError('MCP timeout')
    try:
        request('initialize', {'protocolVersion': '2025-11-25', 'capabilities': {},
            'clientInfo': {'name': 'outbound-e2e', 'version': '1'}})
        mcp.stdin.write('{"jsonrpc":"2.0","method":"notifications/initialized"}\n')
        mcp.stdin.flush()
        journey('MCP', lambda tool, args: request('tools/call', {'name': tool, 'arguments': args})['structuredContent'])
    finally:
        selector.close()
        mcp.stdin.close()
        try: mcp.wait(timeout=5)
        except subprocess.TimeoutExpired: mcp.kill(); mcp.wait(timeout=5)

    sock = socket.socket()
    sock.bind(('127.0.0.1', 0))
    port = sock.getsockname()[1]
    sock.close()
    server = subprocess.Popen([binary, 'serve', '--workspace', str(ws), '--port', str(port)],
        stdout=subprocess.DEVNULL, stderr=subprocess.PIPE)
    def http(tool, args):
        req = urllib.request.Request(f'http://127.0.0.1:{port}/api/tools/{tool}', json.dumps(args).encode(),
            {'Authorization': 'Bearer ' + tokens['north'], 'Content-Type': 'application/json'})
        try:
            with urllib.request.urlopen(req, timeout=5) as response: return json.load(response)
        except urllib.error.HTTPError as error: return json.load(error)
    try:
        deadline = time.monotonic() + 10
        while True:
            try: ok(http('crm_status', {})); break
            except urllib.error.URLError:
                assert time.monotonic() < deadline, 'HTTP startup timeout'
                time.sleep(.05)
        journey('HTTP', http)
    finally:
        server.terminate()
        try: server.wait(timeout=5)
        except subprocess.TimeoutExpired: server.kill(); server.wait(timeout=5)

assert len(checks) == 12, checks
print(json.dumps({'passed': len(checks), 'checks': checks}))
