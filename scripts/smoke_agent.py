#!/usr/bin/env python3
"""Exercise the actual JSON CLI and stdio MCP binary (17 default tools + 3 resources; learning, revenue and marketing are off by default) in a synthetic workspace."""
import hashlib, json, os, pathlib, selectors, subprocess, sys, time

binary, workspace = sys.argv[1:]

def cli(tool, args):
    r = subprocess.run([binary, 'call', '--workspace', workspace, '--tool', tool], input=json.dumps(args), text=True, capture_output=True, timeout=20)
    assert r.returncode == 0, (tool, r.stdout, r.stderr)
    value = json.loads(r.stdout)
    assert value['ok'], value
    return value['data']

status = cli('crm_status', {'section':'all'})
cap = status['capabilities']
assert cap['primary_client'] == 'ai_agent' and not cap['outbound_execution'] and len(cap["tools"]) == 17 and 'crm_revenue' not in cap["tools"]

entity = cli('crm_save_entity', {'key': 'e1', 'entity': {'kind': 'person', 'name': 'Alex Example', 'metadata': {'email': 'alex@example.test'}}})['value']
deal = cli('crm_save_opportunity', {'key': 'd1', 'opportunity': {'title': 'Headless pilot', 'entity_id': entity['id'], 'stage': 'lead', 'currency': 'USD'}})['value']
planned = cli('crm_actions', {'op': 'plan', 'key': 'a1', 'plan': {'opportunity_id': deal['id'], 'channel': 'x', 'recipient': '@alex', 'body': 'Synthetic scope prepared.'}})['value']
assert planned['state'] == 'awaiting_approval'

# Policy mode + native --token-file flag and CRM_AGENT_TOKEN env var both work.
token = 'synthetic-smoke-token'
token_file = pathlib.Path(workspace, 'smoke.token')
token_file.write_text(token + '\n')
token_file.chmod(0o600)
pathlib.Path(workspace, 'policy.json').write_text(json.dumps({
    'principals': [{
        'id': 'smoke-agent',
        'token_sha256': hashlib.sha256(token.encode()).hexdigest(),
        'scopes': {
            'brain:read': 'allow', 'opportunities:read': 'allow', 'opportunities:write': 'allow',
            'audit:read': 'allow', 'events:read': 'allow', 'tasks:read': 'allow', 'tasks:write': 'allow',
            'actions:read': 'allow', 'actions:plan': 'allow', 'actions:work': 'allow', 'health:read': 'allow'
        }
    }]
}))

def scoped_cli(tool, args):
    r = subprocess.run([binary, 'call', '--workspace', workspace, '--token-file', str(token_file), '--tool', tool],
                       input=json.dumps(args), text=True, capture_output=True, timeout=20)
    assert r.returncode == 0, (tool, r.stdout, r.stderr)
    return json.loads(r.stdout)['data']

op_cmd = {'key': 'smoke-intent', 'opportunity': {'title': 'Retry pilot', 'stage': 'lead', 'currency': 'USD'}}
first = scoped_cli('crm_save_opportunity', op_cmd)
again = scoped_cli('crm_save_opportunity', op_cmd)
assert not first['replayed'] and again['replayed'] and first['value'] == again['value']
events = scoped_cli('crm_events', {'audit_all': True})['events']
assert events[-1]['actor'] == 'smoke-agent'

denied = subprocess.run([binary, 'call', '--workspace', workspace, '--token-file', str(token_file), '--tool', 'crm_save_entity'],
                        input='{"key":"no","entity":{"kind":"person","name":"Denied"}}', text=True, capture_output=True, timeout=20)
assert denied.returncode != 0 and json.loads(denied.stdout)['error']['code'] == 'forbidden'

env = os.environ.copy()
env.pop('CRM_AGENT_TOKEN', None)
missing = subprocess.run([binary, 'call', '--workspace', workspace, '--tool', 'crm_status'], input='{}', text=True, capture_output=True, timeout=20, env=env)
assert missing.returncode != 0 and 'agent token required' in missing.stderr

p = subprocess.Popen([binary, 'mcp', '--workspace', workspace, '--token-file', str(token_file)],
                     stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True, bufsize=1, env=env)
sel = selectors.DefaultSelector()
sel.register(p.stdout, selectors.EVENT_READ)

def send(value):
    p.stdin.write(json.dumps(value) + '\n')
    p.stdin.flush()

def request(i, method, params):
    send({'jsonrpc': '2.0', 'id': i, 'method': method, 'params': params})
    deadline = time.monotonic() + 15
    while time.monotonic() < deadline:
        assert sel.select(max(0, deadline - time.monotonic())), 'MCP response timeout'
        line = p.stdout.readline()
        assert line, 'MCP process exited'
        response = json.loads(line)
        if response.get('id') == i:
            assert 'error' not in response, response
            return response['result']
    raise AssertionError('MCP response timeout')

try:
    initialized = request(1, 'initialize', {'protocolVersion': '2025-11-25', 'capabilities': {}, 'clientInfo': {'name': 'agent-smoke', 'version': '1'}})
    assert initialized['serverInfo']['name']=='agentic-crm' and initialized['serverInfo']['version']!='0.18.0-alpha', initialized
    expected_version=os.environ.get('CRM_EXPECTED_RELEASE_VERSION')
    if expected_version: assert initialized['serverInfo']['version']==expected_version, initialized
    send({'jsonrpc': '2.0', 'method': 'notifications/initialized'})
    tools = request(2, 'tools/list', {})['tools']
    assert {t['name'] for t in tools} == set(scoped_cli('crm_status', {'section':'capabilities'})['tools'])
    assert 'crm_save_entity' not in {t['name'] for t in tools}
    resources = request(3, 'resources/list', {})['resources']
    assert len(resources) == 3
    res_status = request(4, 'resources/read', {'uri': 'crm://status'})
    assert 'agentic-crm/v2' in res_status['contents'][0]['text']

    result = request(5, 'tools/call', {'name': 'crm_search', 'arguments': {'query': 'Alex', 'limit': 1}})
    assert result['structuredContent']['ok'] and result['structuredContent']['data']['total'] == 1
    focused = request(50, 'tools/call', {'name':'crm_search', 'arguments':{'query':'Alex','limit':1,'output':{'fields':['items.id'],'max_bytes':512}}})['structuredContent']
    assert focused['ok'] and list(focused['data']['items'][0]) == ['id'] and 'next_offset' in focused['data']
    invalid_budget = request(51, 'tools/call', {'name':'crm_search','arguments':{'output':{'max_bytes':1}}})
    assert invalid_budget['isError'] and invalid_budget['structuredContent']['error']['code'] == 'invalid_input'
    result = request(6, 'tools/call', {'name': 'crm_search', 'arguments': {'limit': 101}})
    assert result['isError'] and result['structuredContent']['error']['code'] == 'invalid_input'
    result = request(7, 'tools/call', {'name': 'crm_save_opportunity', 'arguments': op_cmd})
    assert result['structuredContent']['data']['replayed']

    task = request(8, 'tools/call', {'name': 'crm_tasks', 'arguments': {'op': 'save', 'key': 'mcp-task', 'task': {'title': 'MCP task', 'owner': 'smoke-agent', 'state': 'open'}}})['structuredContent']['data']['value']
    sched = request(9, 'tools/call', {'name': 'crm_actions', 'arguments': {
        'op': 'plan', 'key': 'mcp-sched',
        'plan': {
            'opportunity_id': deal['id'], 'channel': 'telegram', 'recipient': '@robot',
            'body': 'MCP scheduled action', 'scheduled_for': '2026-01-01T00:00:00Z',
            'max_attempts': 2, 'task': {'provider': 'native-tasks', 'id': task['id'], 'revision': task['revision']}
        }
    }})['structuredContent']['data']['value']
    lease = request(10, 'tools/call', {'name': 'crm_actions', 'arguments': {'op': 'claim', 'key': 'mcp-claim', 'claim': {'lease_seconds': 30}}})['structuredContent']['data']['value']['action']
    assert lease['id'] == sched['id']
    done = request(11, 'tools/call', {'name': 'crm_actions', 'arguments': {'op': 'activate', 'key': 'mcp-activate', 'activate': {'id': sched['id'], 'token': lease['lease_token']}}})['structuredContent']['data']['value']
    assert done['state'] == 'awaiting_approval'
    print(json.dumps({'unified_actions_mcp': 'passed', 'resources_mcp': 'passed', 'scoped_replay': 'passed', 'cli_journey': 'passed', 'tool_count': len(tools)}))
finally:
    sel.close()
    p.stdin.close()
    try:
        p.wait(timeout=5)
    except subprocess.TimeoutExpired:
        p.terminate()
        p.wait(timeout=5)
