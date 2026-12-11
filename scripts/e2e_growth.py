#!/usr/bin/env python3
"""Synthetic real-binary growth authorization through CLI, stdio MCP and loopback HTTP."""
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
with tempfile.TemporaryDirectory(prefix='crm-growth-e2e-') as tmp:
    ws = pathlib.Path(tmp) / 'workspace'
    subprocess.run([binary, 'init', '--workspace', str(ws)], check=True, capture_output=True)
    config_path = ws / 'config.json'
    config = json.loads(config_path.read_text())
    config.setdefault('execution', {})['auto_approve'] = ['*']
    config['modules'] = {'learning': True, 'revenue': True, 'marketing': True}
    config['products'] = [{'id': p, 'name': 'Synthetic ' + p} for p in ('a', 'b', 'c')]
    config_path.write_text(json.dumps(config))
    tokens = {name: 'synthetic-growth-' + name for name in ('north', 'south')}
    policy = {'principals': [{'id': name, 'role': 'sales', 'person': name,
        'team': name, 'visibility': 'own', 'scopes': {'brain:write': 'allow'},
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

    def entity(name):
        return ok(cli('north', 'crm_save_entity', {'key': 'entity-' + name, 'entity': {
            'kind': 'organization', 'name': 'Synthetic ' + name}}))['value']

    def deal(actor, key, ent, products, stage='won'):
        return ok(cli(actor, 'crm_save_opportunity', {'key': key, 'opportunity': {
            'title': 'Synthetic ' + key, 'stage': stage, 'currency': 'USD',
            'entity_id': ent['id'], 'products': products}}))['value']

    training = entity('training')
    target = entity('target')
    other = entity('other')
    training_deal = deal('north', 'training-deal', training, ['a'])
    deal('north', 'training-later', training, ['b'])
    target_deal = deal('north', 'target-deal', target, ['a'])
    deal('north', 'other-deal', other, ['c'])
    lead = deal('north', 'visible-lead', other, [], 'lead')
    hidden = deal('south', 'hidden-purchase', target, ['a'])
    source = ok(cli('north', 'crm_sources', {'op': 'record', 'key': 'own-source', 'source': {
        'kind': 'message', 'external_ref': 'synthetic-growth-own', 'opportunity_id': training_deal['id'],
        'occurred_at': '2026-12-01T10:00:00Z', 'visibility': 'private',
        'text': 'Synthetic customer: I rate this product 10.'}}))['value']
    private = ok(cli('south', 'crm_sources', {'op': 'record', 'key': 'private-source', 'source': {
        'kind': 'message', 'external_ref': 'synthetic-growth-private', 'entity_ids': [training['id']],
        'occurred_at': '2026-12-01T10:00:00Z', 'visibility': 'private',
        'text': 'Synthetic private customer answer.'}}))['value']
    ok(cli('south', 'crm_learning', {'op': 'record_nps', 'key': 'hidden-nps', 'nps': {
        'recipient': 'target@example.test', 'score': 2, 'entity_id': target['id'],
        'opportunity_id': hidden['id'], 'product': 'a'}}))

    lead_source = ok(cli('north', 'crm_sources', {'op': 'record', 'key': 'lead-source', 'source': {
        'kind': 'message', 'external_ref': 'synthetic-growth-lead', 'opportunity_id': lead['id'],
        'occurred_at': '2026-12-01T10:00:00Z', 'visibility': 'private',
        'text': 'Synthetic customer: yes, let us meet.'}}))['value']
    lead_action = ok(cli('north', 'crm_actions', {'op': 'plan', 'key': 'lead-action', 'plan': {
        'opportunity_id': lead['id'], 'channel': 'email', 'recipient': 'lead@example.test',
        'body': 'Synthetic meeting invitation'}}))['value']
    ok(cli('north', 'crm_actions', {'op': 'dispatch', 'key': 'lead-dispatch', 'dispatch': {
        'action_id': lead_action['id'], 'payload_hash': lead_action['payload_hash']}}))
    ok(cli('north', 'crm_learning', {'op': 'record_response', 'key': 'lead-response', 'response': {
        'action_id': lead_action['id'], 'kind': 'positive', 'source_id': lead_source['id']}}))

    def journey(label, call):
        def invoke(tool, args):
            args = dict(args)
            if 'key' in args:
                args['key'] = label + '-' + args['key']
            return call(tool, args)
        own = {'recipient': 'training@example.test', 'score': 10, 'entity_id': training['id'],
            'opportunity_id': training_deal['id'], 'product': 'a', 'source_id': source['id']}
        recorded = ok(invoke('crm_learning', {'op': 'record_nps', 'key': 'own-nps', 'nps': own}))['value']
        assert recorded['category'] == 'promoter' and recorded['customer'] == training['id'], recorded
        replay = ok(invoke('crm_learning', {'op': 'record_nps', 'key': 'own-nps', 'nps': own}))
        assert replay['replayed'] and replay['value']['id'] == recorded['id'], replay
        checks.append(label + ': authorized NPS and idempotent replay')

        denied(invoke('crm_learning', {'op': 'record_nps', 'key': 'future-nps',
            'nps': dict(own, at='2099-01-01T00:00:00Z')}))
        denied(invoke('crm_learning', {'op': 'record_nps', 'key': 'hidden-nps', 'nps': {
            'recipient': 'target@example.test', 'score': 10, 'opportunity_id': hidden['id']}}), 'not_found')
        denied(invoke('crm_learning', {'op': 'record_nps', 'key': 'mismatch-nps',
            'nps': dict(own, entity_id=target['id'])}))
        denied(invoke('crm_learning', {'op': 'record_nps', 'key': 'private-nps',
            'nps': dict(own, source_id=private['id'])}), 'not_found')
        checks.append(label + ': future, cross-owner, mismatched-customer and private-source NPS denied')

        report = ok(invoke('crm_learning', {'op': 'nps', 'group_by': 'owner'}))
        assert report['overall']['responses'] == 1 and report['overall']['detractors'] == 0, report
        assert {g['group'] for g in report['groups']} == {'north'}, report
        offers = ok(invoke('crm_learning', {'op': 'offers', 'customer': target['id'], 'min_support': 1}))
        candidates = [o for o in offers['offers'] if o['customer'] == target['id'] and o['product'] == 'b']
        assert len(candidates) == 1, offers
        assert 'last_nps' not in candidates[0] and candidates[0].get('blocked') != 'detractor', candidates[0]
        checks.append(label + ': reports and product offers exclude hidden NPS')

        win = ok(invoke('crm_learning', {'op': 'win_score', 'opportunity_id': lead['id']}))
        assert len(win['scores']) == 1, win
        score = win['scores'][0]
        assert score['opportunity_id'] == lead['id'] and 0 <= score['score'] <= 100, score
        assert 0 <= score['stage_base'] <= 100 and isinstance(score['factors'], list), score
        assert isinstance(score['reasons'], list) and win['note'], win
        denied(invoke('crm_learning', {'op': 'win_score', 'opportunity_id': hidden['id']}), 'not_found')
        checks.append(label + ': visible win-score contract and hidden opportunity denial')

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
            'clientInfo': {'name': 'growth-e2e', 'version': '1'}})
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
