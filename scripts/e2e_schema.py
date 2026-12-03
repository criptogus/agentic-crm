#!/usr/bin/env python3
"""Real CLI, HTTP, stdio MCP and worker schema/webhook journeys."""
import hashlib, http.server, json, os, pathlib, selectors, socket, sqlite3
import subprocess, sys, tempfile, threading, time, urllib.error, urllib.request

binary = str(pathlib.Path(sys.argv[1]).resolve())
checks = []
received, redirected, attempts = [], [], []

class Receiver(http.server.BaseHTTPRequestHandler):
    def log_message(self, *args): pass
    def do_POST(self):
        body = json.loads(self.rfile.read(int(self.headers['Content-Length'])))
        if self.path == '/redirect':
            attempts.append(body)
            self.send_response(307)
            self.send_header('Location', f'http://127.0.0.1:{self.server.server_port}/escaped')
        else:
            (redirected if self.path == '/escaped' else received).append(body)
            self.send_response(200)
        self.end_headers()

with tempfile.TemporaryDirectory(prefix='crm-schema-e2e-') as tmp:
    ws = pathlib.Path(tmp) / 'workspace'
    subprocess.run([binary, 'init', '--workspace', str(ws)], check=True, capture_output=True)
    config_path = ws / 'config.json'
    config = json.loads(config_path.read_text())
    config['schema'] = {
        'pipelines': [{'id': 'accounts', 'name': 'Accounts', 'kind': 'account', 'stages': [
            {'id': 'active', 'name': 'Active', 'category': 'open'},
            {'id': 'renewed', 'name': 'Renewed', 'category': 'won'}
        ]}],
        'fields': [{'key': 'segment', 'type': 'enum', 'options': ['smb', 'enterprise'], 'required': True}]
    }
    server = http.server.ThreadingHTTPServer(('127.0.0.1', 0), Receiver)
    thread = threading.Thread(target=server.serve_forever, daemon=True)
    thread.start()
    base = f'http://127.0.0.1:{server.server_port}'
    config['webhooks'] = [
        {'url': base + '/hook', 'operations': ['save_opportunity']},
        {'url': base + '/redirect', 'operations': ['save_opportunity']}
    ]
    config_path.write_text(json.dumps(config))

    tokens = {'full': 'synthetic-schema-full', 'limited': 'synthetic-schema-limited'}
    policy = {'principals': [
        {'id': 'full', 'role': 'crm_manager', 'token_sha256': hashlib.sha256(tokens['full'].encode()).hexdigest()},
        {'id': 'limited', 'token_sha256': hashlib.sha256(tokens['limited'].encode()).hexdigest(),
         'scopes': {'opportunities:read': 'allow', 'brain:read': 'allow', 'intelligence:read': 'allow', 'sources:read': 'deny', 'commitments:read': 'deny', 'actions:read': 'deny'}}
    ]}
    (ws / 'policy.json').write_text(json.dumps(policy))

    def env(actor='full'):
        return dict(os.environ, CRM_AGENT_TOKEN=tokens[actor])

    def cli(tool, args, actor='full', ok=True):
        p = subprocess.run([binary, 'call', '--workspace', str(ws), '--tool', tool], input=json.dumps(args),
                           text=True, capture_output=True, env=env(actor), timeout=20)
        r = json.loads(p.stdout)
        assert r['ok'] == ok, (tool, r, p.stderr)
        assert (p.returncode == 0) == ok, (tool, p.returncode)
        return r['data'] if ok else r['error']

    def save(key, deal, ok=True):
        r = cli('crm_save_opportunity', {'key': key, 'opportunity': deal}, ok=ok)
        return r['value'] if ok else r

    schema = cli('crm_status', {'section': 'schema'})
    assert schema['schema']['pipelines']
    draft = {'title': 'Synthetic renewal', 'pipeline': 'accounts', 'stage': 'active', 'currency': 'USD'}
    assert save('invalid', draft, False)['code'] == 'operation_failed'
    deal = save('create', dict(draft, fields={'segment': 'smb'}))
    assert deal['category'] == 'open'
    batch = cli('crm_events', {'operations': ['save_opportunity']})
    assert len(batch['events']) == 1
    cursor = batch['cursor']
    deal['stage'] = 'renewed'
    deal = save('win', deal)
    assert deal['category'] == 'won'
    batch = cli('crm_events', {'after': cursor, 'operations': ['save_opportunity']})
    assert len(batch['events']) == 1 and batch['cursor'] > cursor
    assert cli('crm_events', {'after': batch['cursor']})['events'] == []
    assert cli('crm_get_context', {'opportunity_id': deal['id']}, 'limited', False)['code'] == 'forbidden'
    assert len(cli('crm_get_context', {'opportunity_id': deal['id']})['timeline']) == 2
    history = cli('crm_reports', {'kind': 'pipeline_history'})['stages']
    assert any(x['stage'] == 'active' and x['exited'] == 1 and x['reached_won'] == 1 for x in history), history
    checks.append('CLI schema validation, writes, cursor, context authorization and stage history')

    mcp = subprocess.Popen([binary, 'mcp', '--workspace', str(ws)], stdin=subprocess.PIPE, stdout=subprocess.PIPE,
                           stderr=subprocess.PIPE, text=True, bufsize=1, env=env())
    sel = selectors.DefaultSelector()
    sel.register(mcp.stdout, selectors.EVENT_READ)
    def request(i, method, params):
        mcp.stdin.write(json.dumps({'jsonrpc': '2.0', 'id': i, 'method': method, 'params': params}) + '\n')
        mcp.stdin.flush()
        deadline = time.monotonic() + 15
        while time.monotonic() < deadline:
            assert sel.select(max(0, deadline - time.monotonic())), 'MCP timeout'
            r = json.loads(mcp.stdout.readline())
            if r.get('id') == i:
                assert 'error' not in r, r
                return r['result']
        raise AssertionError('MCP timeout')
    try:
        request(1, 'initialize', {'protocolVersion': '2025-11-25', 'capabilities': {}, 'clientInfo': {'name': 'schema-e2e', 'version': '1'}})
        mcp.stdin.write('{"jsonrpc":"2.0","method":"notifications/initialized"}\n')
        mcp.stdin.flush()
        for i, (tool, args) in enumerate([
            ('crm_status', {'section': 'schema'}),
            ('crm_events', {'after': cursor}),
            ('crm_get_context', {'opportunity_id': deal['id']}),
            ('crm_reports', {'kind': 'pipeline_history'})
        ], 2):
            r = request(i, 'tools/call', {'name': tool, 'arguments': args})
            assert r['structuredContent']['ok'], r
        checks.append('real stdio MCP schema, event, context and history calls')
    finally:
        sel.close()
        mcp.stdin.close()
        try: mcp.wait(timeout=5)
        except subprocess.TimeoutExpired: mcp.terminate(); mcp.wait(timeout=5)

    sock = socket.socket(); sock.bind(('127.0.0.1', 0)); port = sock.getsockname()[1]; sock.close()
    http_proc = subprocess.Popen([binary, 'serve', '--workspace', str(ws), '--port', str(port)], stdout=subprocess.DEVNULL, stderr=subprocess.PIPE)
    def http_call(actor):
        req = urllib.request.Request(f'http://127.0.0.1:{port}/api/tools/crm_get_context',
            json.dumps({'opportunity_id': deal['id']}).encode(), {'Authorization': 'Bearer ' + tokens[actor], 'Content-Type': 'application/json'})
        try:
            with urllib.request.urlopen(req, timeout=2) as r: return r.status, json.load(r)
        except urllib.error.HTTPError as e: return e.code, json.load(e)
    try:
        deadline = time.monotonic() + 10
        while True:
            try: status, r = http_call('full'); break
            except urllib.error.URLError:
                assert time.monotonic() < deadline, 'HTTP startup timeout'; time.sleep(.05)
        assert status == 200 and r['ok'], r
        status, r = http_call('limited')
        assert status == 403 and r['error']['code'] == 'forbidden', (status, r)
        checks.append('HTTP context allowed and denied principals')
    finally:
        http_proc.terminate()
        http_proc.wait(timeout=5)

    worker = subprocess.Popen([binary, 'work', '--workspace', str(ws), '--interval', '1s'], env=env(),
                              stdout=subprocess.DEVNULL, stderr=subprocess.PIPE)
    try:
        deadline = time.monotonic() + 15
        while len(received) < 2 or len(attempts) < 2:
            assert worker.poll() is None, worker.stderr.read()
            assert time.monotonic() < deadline, (len(received), len(attempts))
            time.sleep(.05)
        assert not redirected, redirected
        assert [x['event']['operation'] for x in received] == ['save_opportunity'] * 2
    finally:
        worker.terminate()
        worker.wait(timeout=5)
    count = len(received)
    subprocess.run([binary, 'work', '--workspace', str(ws), '--once'], env=env(), check=True, capture_output=True, timeout=15)
    assert len(received) == count and not redirected
    with sqlite3.connect(ws / 'crm.db') as db:
        assert db.execute('SELECT after FROM webhook_cursors WHERE url=?', (base + '/hook',)).fetchone()[0] >= batch['cursor']
        row = db.execute('SELECT after FROM webhook_cursors WHERE url=?', (base + '/redirect',)).fetchone()
        assert row is None or row[0] == 0, row
    checks.append('running worker delivery, redirect rejection/retry and restart cursor persistence')
    server.shutdown()
    server.server_close()
    thread.join(timeout=5)

assert checks
print(json.dumps({'passed': len(checks), 'checks': checks}))
