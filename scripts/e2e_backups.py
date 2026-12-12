#!/usr/bin/env python3
"""Real CLI/MCP/HTTP backup journeys in disposable synthetic workspaces."""
import concurrent.futures, hashlib, json, os, pathlib, selectors, socket, subprocess, sys, tempfile, time
import urllib.error, urllib.request

binary = str(pathlib.Path(sys.argv[1]).resolve())
checks = []

def run(args, *, payload=None, token=None, success=True):
    env = os.environ.copy()
    env.pop('CRM_AGENT_TOKEN', None)
    if token:
        env['CRM_AGENT_TOKEN'] = token
    p = subprocess.run(args, input=None if payload is None else json.dumps(payload), env=env,
                       text=True, capture_output=True, timeout=40)
    assert (p.returncode == 0) == success, (args, p.returncode, p.stdout, p.stderr)
    return json.loads(p.stdout) if p.stdout.strip() else None

with tempfile.TemporaryDirectory(prefix='crm-backups-e2e-') as tmp:
    root = pathlib.Path(tmp)
    ws, backup_dir, key = root/'workspace', root/'sealed', root/'owner.key'
    recipient = run([binary, 'backup-keygen', '--out', str(key)])['recipient']
    run([binary, 'setup', '--workspace', str(ws), '--backup-dir', str(backup_dir), '--backup-recipient', recipient, '--no-worker'])
    token = (ws/'grokbot.token').read_text().strip()

    def cli(tool, args=None, *, use_token=token, error=None):
        r = run([binary, 'call', '--workspace', str(ws), '--tool', tool], payload=args or {},
                token=use_token, success=error is None)
        assert r['ok'] == (error is None), r
        if error:
            assert r['error']['code'] == error, r
            return r
        return r['data']

    cli('crm_save_opportunity', {'key': 'seed', 'opportunity': {'title': 'Synthetic backup opportunity', 'stage': 'lead', 'currency': 'USD'}})
    first = cli('crm_backups', {'op': 'run'})
    status = cli('crm_backups', {'op': 'status'})['status']
    assert status['last']['file'] == first['file'] and first['file'] in status['pending_uploads'], status

    def receipt(m, keyname):
        return {'op': 'record_upload', 'key': keyname, 'upload': {
            'file': m['file'], 'destination': 'other', 'remote_ref': 'synthetic://sealed/' + m['file'],
            'remote_bytes': m['bytes'], 'remote_sha256': m['sha256']
        }}

    cmd = receipt(first, 'upload-cli')
    assert not cli('crm_backups', cmd)['replayed']
    assert cli('crm_backups', cmd)['replayed']
    assert first['file'] not in cli('crm_backups', {'op': 'status'})['status']['pending_uploads']
    checks.append('generated setup token: scoped CLI backup/status/upload and restart replay')

    config = json.loads((ws/'mcp.json').read_text())['mcpServers']['agentic-crm']
    mcp = subprocess.Popen([config['command'], *config['args']], stdin=subprocess.PIPE,
                           stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True, bufsize=1)
    sel = selectors.DefaultSelector()
    sel.register(mcp.stdout, selectors.EVENT_READ)
    def request(i, method, params):
        mcp.stdin.write(json.dumps({'jsonrpc': '2.0', 'id': i, 'method': method, 'params': params}) + '\n')
        mcp.stdin.flush()
        deadline = time.monotonic() + 20
        while time.monotonic() < deadline:
            assert sel.select(max(0, deadline - time.monotonic())), 'MCP timeout'
            line = mcp.stdout.readline()
            assert line, 'MCP exited'
            response = json.loads(line)
            if response.get('id') == i:
                assert 'error' not in response, response
                return response['result']
        raise AssertionError('MCP timeout')
    def mcall(i, name, args=None):
        r = request(i, 'tools/call', {'name': name, 'arguments': args or {}})['structuredContent']
        assert r['ok'], r
        return r['data']
    try:
        request(1, 'initialize', {'protocolVersion': '2025-11-25', 'capabilities': {}, 'clientInfo': {'name': 'backup-e2e', 'version': '1'}})
        mcp.stdin.write('{"jsonrpc":"2.0","method":"notifications/initialized"}\n')
        mcp.stdin.flush()
        second = mcall(2, 'crm_backups', {'op': 'run'})
        assert mcall(3, 'crm_backups', {'op': 'status'})['status']['backups']
        assert not mcall(4, 'crm_backups', receipt(second, 'upload-mcp'))['replayed']
        checks.append('generated MCP configuration: backup/status/upload receipt')
    finally:
        sel.close()
        mcp.stdin.close()
        try: mcp.wait(timeout=5)
        except subprocess.TimeoutExpired: mcp.kill(); mcp.wait(timeout=5)

    policy = json.loads((ws/'policy.json').read_text())
    denied = 'synthetic-backup-denied'
    policy['principals'].append({'id': 'denied', 'token_sha256': hashlib.sha256(denied.encode()).hexdigest(),
                                 'role': 'worker', 'scopes': {'backups:run': 'deny'}})
    (ws/'policy.json').write_text(json.dumps(policy))
    sock = socket.socket(); sock.bind(('127.0.0.1', 0)); port = sock.getsockname()[1]; sock.close()
    server = subprocess.Popen([binary, 'serve', '--workspace', str(ws), '--port', str(port)],
                              stdout=subprocess.DEVNULL, stderr=subprocess.PIPE)
    def http(tool, args=None, use_token=token):
        req = urllib.request.Request(f'http://127.0.0.1:{port}/api/tools/{tool}', json.dumps(args or {}).encode(),
                                     {'Authorization': 'Bearer ' + use_token, 'Content-Type': 'application/json'})
        try:
            with urllib.request.urlopen(req, timeout=20) as response: return json.load(response)
        except urllib.error.HTTPError as e: return json.load(e)
    try:
        deadline = time.monotonic() + 10
        while True:
            try: r = http('crm_backups', {'op': 'status'}); break
            except urllib.error.URLError:
                assert time.monotonic() < deadline, 'HTTP startup timeout'; time.sleep(.05)
        assert r['ok'], r
        r = http('crm_backups', {'op': 'run'})
        assert r['ok'], r
        r = http('crm_backups', receipt(r['data'], 'upload-http'))
        assert r['ok'], r
        for op in ['run', 'status']:
            r = http('crm_backups', {'op': op}, use_token=denied)
            assert not r['ok'] and r['error']['code'] == 'forbidden', r
        checks.append('HTTP backup/status/upload and scope denial')
    finally:
        server.terminate()
        server.wait(timeout=5)

    with concurrent.futures.ThreadPoolExecutor(max_workers=4) as pool:
        manifests = list(pool.map(lambda _: cli('crm_backups', {'op': 'run'}), range(8)))
    assert len({m['file'] for m in manifests}) == 8, manifests
    checks.append('simultaneous backup invocations produce distinct names')

    latest = cli('crm_backups', {'op': 'run'})
    sealed = backup_dir / latest['file']
    assert hashlib.sha256(sealed.read_bytes()).hexdigest() == latest['sha256']

    def verify(path=sealed, identity=key, success=True):
        return run([binary, 'verify-backup', '--from', str(path), '--identity', str(identity)], success=success)

    assert verify()['verified']
    restored = root / 'restored'
    result = run([binary, 'restore', '--from', str(sealed), '--identity', str(key), '--workspace', str(restored)])
    assert result['opportunities'] == 1, result
    assert (restored/'config.json').exists()
    run([binary, 'restore', '--from', str(sealed), '--identity', str(key), '--workspace', str(restored)], success=False)
    wrong = root / 'wrong.key'
    run([binary, 'backup-keygen', '--out', str(wrong)])
    verify(identity=wrong, success=False)
    def offline(identity, accepted):
        args=[binary,'verify-backup','--offline','--identity','-','--from',str(sealed)]
        result=subprocess.run(args,input=identity,capture_output=True,timeout=40)
        assert (result.returncode==0)==accepted
        assert identity not in result.stdout+result.stderr and str(root).encode() not in result.stdout+result.stderr
        if accepted:
            assert json.loads(result.stdout)==dict(archive_verified=True,sha256=latest['sha256'],
                schema_version=latest['schema_version'],integrity='ok',runtime_verified=False,external_sources_checked=False)
    offline(key.read_bytes(),True)
    offline(wrong.read_bytes(),False)
    offline(b'x'*65537,False)
    checks.append('offline owner recovery, redacted attestation and rejected foreign or oversized identities')
    damaged = root / 'damaged.age'
    data = bytearray(sealed.read_bytes()); data[-10] ^= 255; damaged.write_bytes(data)
    pathlib.Path(str(damaged) + '.json').write_bytes(pathlib.Path(str(sealed) + '.json').read_bytes())
    verify(damaged, success=False)
    orphan = root / 'orphan.age'
    orphan.write_bytes(sealed.read_bytes())
    verify(orphan, success=False)
    checks.append('CLI restore roundtrip, nonempty target denial, wrong key, tamper and missing manifest')

    victim = root / 'victim'
    victim.write_text('must survive rotation')
    forged = dict(latest, file='../victim', created_at='2000-01-01T00:00:00Z')
    (backup_dir/'forged.tar.gz.age.json').write_text(json.dumps(forged))
    subprocess.run([binary, 'backup', '--workspace', str(ws)], capture_output=True, text=True, timeout=30)
    assert victim.read_text() == 'must survive rotation'
    (backup_dir/'forged.tar.gz.age.json').unlink()
    checks.append('rotation never deletes a manifest traversal target')

    cfg = json.loads((ws/'config.json').read_text())
    cfg['backup']['dir'] = str(root/'worker-denied')
    (ws/'config.json').write_text(json.dumps(cfg))
    before = list((root/'worker-denied').glob('*'))
    r = run([binary, 'work', '--workspace', str(ws), '--once'], token=denied, success=False)
    assert r['error']['code'] == 'forbidden' and list((root/'worker-denied').glob('*')) == before
    policy['principals'][-1]['scopes'] = {'backups:run': 'allow', 'automation:write': 'deny'}
    (ws/'policy.json').write_text(json.dumps(policy))
    r = run([binary, 'work', '--workspace', str(ws), '--once'], token=denied, success=False)
    assert r['error']['code'] == 'forbidden' and not list((root/'worker-denied').glob('*')), r
    policy['principals'][-1]['scopes'] = {'backups:run': 'require_approval'}
    (ws/'policy.json').write_text(json.dumps(policy))
    r = run([binary, 'work', '--workspace', str(ws), '--once'], token=denied, success=False)
    assert r['error']['code'] == 'approval_required' and not list((root/'worker-denied').glob('*')), r
    worker = (ws/'tokens/worker.token').read_text().strip()
    r = run([binary, 'work', '--workspace', str(ws), '--once'], token=worker)
    assert r['ok'] and list((root/'worker-denied').glob('*.age')), r
    blocked = root / 'not-a-directory'
    blocked.write_text('synthetic obstacle')
    cfg['backup']['dir'] = str(blocked)
    (ws/'config.json').write_text(json.dumps(cfg))
    r = run([binary, 'work', '--workspace', str(ws), '--once'], token=worker, success=False)
    assert r['error']['code'] == 'operation_failed', r
    checks.append('worker deny/approval/cycle checks, authorized scheduled backup and destination failure')

assert checks
print(json.dumps({'passed': len(checks), 'checks': checks}, indent=2))
