#!/usr/bin/env python3
"""Real CLI/HTTP/MCP acceptance with synthetic imports and canonical SQLite tasks."""
import datetime as dt
import hashlib
import json
import os
from pathlib import Path
import selectors
import socket
import sqlite3
import subprocess
import sys
import tempfile
import time

ROOT = Path(__file__).resolve().parents[1]
binary = str(Path(sys.argv[1]).resolve())
checks = []


def run(args, payload=None, success=True):
    p = subprocess.run([str(x) for x in args], input=json.dumps(payload) if payload is not None else None,
                       text=True, capture_output=True, timeout=30)
    assert (p.returncode == 0) == success, (args, p.stdout, p.stderr)
    return json.loads(p.stdout) if p.stdout.strip() else None


with tempfile.TemporaryDirectory(prefix='crm-integration-') as tmp:
    root = Path(tmp)
    ws = root / 'workspace'
    run([binary, 'init', '--workspace', ws])
    run([binary, 'call', '--workspace', ws, '--tool', 'crm_save_entity'],
        {'key': 'fixture-entity', 'entity': {'kind': 'person', 'name': 'Example Person'}})
    source = root / 'deals.csv'
    source.write_text('id,title,stage,amount\nfixture-1,Example subscription,lead,125\nfixture-2,Example service,won,400\n')
    plan = {'source': {'kind': 'csv', 'path': str(source), 'id_column': 'id', 'namespace': 'fictional-demo-v1'},
            'pipeline': 'default', 'title_field': 'title', 'stage_field': 'stage',
            'stage_map': {'lead': 'lead', 'won': 'won'}, 'amount_field': 'amount',
            'amount_scale': 100, 'default_currency': 'USD'}
    planpath = root / 'plan.json'
    planpath.write_text(json.dumps(plan))

    def verify(name, apply=False, success=True, planfile=planpath):
        args = [sys.executable, ROOT/'scripts/verify_integration.py', '--binary', binary,
                '--workspace', ws, '--plan', planfile, '--output-dir', root/name]
        try:
            return run(args + (['--apply'] if apply else []), success=success)
        except AssertionError:
            if (root/name/'report.json').exists():
                print((root/name/'report.json').read_text(), flush=True)
            raise

    before = source.read_bytes()
    verify('not-applied', success=False)
    verify('accepted', apply=True)
    report = json.loads((root/'accepted/report.json').read_text())
    assert report['records'] == 2 and report['ok'] and report['applied']
    replay = json.loads((root/'accepted/replay.json').read_text())
    assert replay['unchanged'] == 2 and replay['create'] == replay['update'] == 0
    assert (root/'accepted/backup/crm.db').is_file() and source.read_bytes() == before
    assert (root/'accepted/report.json').stat().st_mode & 0o077 == 0
    verify('read-only-parity')
    verify('accepted', apply=True, success=False)  # Existing artifacts cannot be overwritten.
    checks.append('CLI pinned import, consistent backup, source parity and idempotent replay')
    source.write_text(before.decode().replace('fixture-2,', 'fixture-1,'))
    verify('duplicate-rejected', apply=True, success=False)
    source.write_bytes(before)
    bad = {**plan, 'source': {**plan['source'], 'namespace': ''}}
    badpath = root/'bad-plan.json'; badpath.write_text(json.dumps(bad))
    verify('namespace-rejected', apply=True, success=False, planfile=badpath)
    verify('still-matching')
    source.write_text('id,title,stage,amount\n')
    verify('empty-source-rejected', apply=True, success=False)
    source.write_bytes(before)
    checks.append('Duplicate source IDs, empty source and missing namespace rejected before apply')
    sourcefolder = root/'notes'; sourcefolder.mkdir()
    (sourcefolder/'bad.md').write_text('---\ntitle: First\ntitle: Conflicting\nstage: lead\n---\nOriginal body.\n')
    badpath.write_text(json.dumps({**plan, 'source': {'kind': 'markdown', 'path': str(sourcefolder), 'namespace': 'bad-yaml'}}))
    invalid_before = (sourcefolder/'bad.md').read_bytes()
    verify('yaml-rejected', apply=True, success=False, planfile=badpath)
    assert (sourcefolder/'bad.md').read_bytes() == invalid_before
    run([sys.executable, ROOT/'scripts/verify_integration.py', '--binary', binary, '--workspace', ws,
         '--plan', badpath, '--output-dir', sourcefolder/'must-not-exist'], success=False)
    assert not (sourcefolder/'must-not-exist').exists()
    checks.append('Malformed YAML and overlapping output rejected without modifying source')

    db = root/'canonical.db'
    with sqlite3.connect(db) as con:
        con.executescript((ROOT/'examples/integration/ledger.sql').read_text())
    mapping = ROOT/'examples/integration/task-mapping.json'
    snapshot = root/'canonical-tasks.json'

    def bridge(success=True, database=db, output=snapshot, mapfile=mapping):
        return run([sys.executable, ROOT/'scripts/task_bridge.py', '--database', database,
                    '--mapping', mapfile, '--output', output], success=success)

    raw_db = db.read_bytes()
    assert bridge()['tasks'] == 2 and db.read_bytes() == raw_db
    first = json.loads(snapshot.read_text())['tasks']
    bridge()
    assert first == json.loads(snapshot.read_text())['tasks']
    assert snapshot.stat().st_mode & 0o077 == 0
    cfgpath = ws/'config.json'; cfg = json.loads(cfgpath.read_text())
    cfg['tasks'] = {'mode': 'json', 'path': str(snapshot), 'namespace': 'fictional-authority', 'max_age_seconds': 60}
    cfgpath.write_text(json.dumps(cfg))
    token = root/'demo.token'; token.write_text('synthetic-integration-token'); token.chmod(0o600)
    (ws/'policy.json').write_text(json.dumps({'principals': [{'id': 'demo-agent', 'visibility': 'all',
        'token_sha256': hashlib.sha256(token.read_bytes()).hexdigest(),
        'scopes': {'tasks:read': 'allow', 'tasks:write': 'allow', 'health:read': 'allow'}}]}))
    sock = socket.socket(); sock.bind(('127.0.0.1', 0)); port = sock.getsockname()[1]; sock.close()
    server = subprocess.Popen([binary, 'serve', '--workspace', str(ws), '--port', str(port)], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
    url = f'http://127.0.0.1:{port}'
    try:
        deadline = time.monotonic()+10
        while True:
            try:
                with socket.create_connection(('127.0.0.1', port), timeout=.2): break
            except OSError:
                assert time.monotonic() < deadline; time.sleep(.05)

        def remote(tool, args, success=True):
            return run([binary, 'call', '--remote', url, '--token-file', token, '--tool', tool], args, success)

        tasks = remote('crm_tasks', {'op': 'list'})['data']['items']
        assert tasks == first
        denied = remote('crm_tasks', {'op': 'save', 'key': 'no-external-write', 'task': {'title': 'No write', 'owner': 'demo-agent', 'state': 'open'}}, success=False)
        assert not denied['ok'] and db.read_bytes() == raw_db
        with sqlite3.connect(db) as con:
            con.execute("UPDATE work_items SET status='completed', updated_at='revision-3', completion_ref='https://example.test/evidence/1' WHERE task_id='fixture:001'")
        bridge()
        updated = remote('crm_tasks', {'op': 'list'})['data']['items']
        assert len(updated) == 2 and all(t['state'] == 'done' for t in updated)
        assert updated[0]['id'] == first[0]['id'] and updated[0]['revision'] != first[0]['revision']
        checks.append('Real HTTP canonical completion, stable IDs and external write denial')
        old = snapshot.read_bytes()
        bridge(database=root/'missing.db', success=False)
        assert snapshot.read_bytes() == old and not (root/'missing.db').exists()
        with sqlite3.connect(db) as con:
            con.execute("UPDATE work_items SET completion_ref=NULL WHERE task_id='fixture:001'")
        bridge(success=False)
        assert snapshot.read_bytes() == old
        with sqlite3.connect(db) as con:
            con.execute("UPDATE work_items SET completion_ref='https://example.test/evidence/1' WHERE task_id='fixture:001'")
        stale = json.loads(snapshot.read_text()); stale['generated_at'] = (dt.datetime.now(dt.timezone.utc)-dt.timedelta(minutes=5)).isoformat()
        snapshot.write_text(json.dumps(stale))
        assert not remote('crm_tasks', {'op': 'list'}, success=False)['ok']
        bridge(); assert remote('crm_tasks', {'op': 'list'})['ok']
        checks.append('Missing source, missing completion evidence and stale snapshot fail closed')
        proc = subprocess.Popen([binary, 'mcp', '--remote', url, '--token-file', str(token)], stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.DEVNULL, text=True)
        try:
            sel = selectors.DefaultSelector(); sel.register(proc.stdout, selectors.EVENT_READ)
            for i, method, params in [(1, 'initialize', {'protocolVersion': '2024-11-05', 'capabilities': {}, 'clientInfo': {'name': 'synthetic', 'version': '1'}}), (2, 'tools/list', {}), (3, 'tools/call', {'name': 'crm_tasks', 'arguments': {'op': 'list'}})]:
                proc.stdin.write(json.dumps({'jsonrpc': '2.0', 'id': i, 'method': method, 'params': params})+'\n'); proc.stdin.flush()
                assert sel.select(10); answer = json.loads(proc.stdout.readline()); assert 'result' in answer
            assert 'fixture:001' in json.dumps(answer) and not answer['result'].get('isError')
        finally:
            proc.terminate(); proc.wait(timeout=5)
        checks.append('Actual MCP discovery and task reads over authenticated HTTP')
    finally:
        server.terminate(); server.wait(timeout=5)
    bridge(output=db, success=False)
    bridge(output=Path(str(db)+'-wal'), success=False)
    bridge(output=Path(str(db)+'-journal'), success=False)
    alias = root/'alias.db'; os.link(db, alias); bridge(output=alias, success=False)
    assert db.is_file()
    with sqlite3.connect(db) as con:
        con.execute("UPDATE work_items SET status='blocked'")
    bridge(success=False)
    with sqlite3.connect(db) as con:
        con.execute('DELETE FROM work_items')
    bridge(success=False)
    checks.append('Source/sidecar/hardlink overwrite and empty/fully-withheld sources rejected')
    # Committed WAL rows are visible; uncommitted changes must not leak into snapshots.
    with sqlite3.connect(db) as con:
        con.execute('PRAGMA journal_mode=WAL')
        con.execute("INSERT INTO work_items VALUES ('fixture:wal','WAL example','demo-agent','open','v1',NULL)")
        con.commit()
        assert bridge()['tasks'] == 1
        stable = json.loads(snapshot.read_text())['tasks']
        con.execute("UPDATE work_items SET summary='Uncommitted example'")
        bridge()
        assert json.loads(snapshot.read_text())['tasks'] == stable
        con.rollback()
        con.execute("UPDATE work_items SET status='unmapped'")
        con.commit()
        bridge(success=False)
        con.execute("UPDATE work_items SET status='open', summary=?", ('x'*301,))
        con.commit()
        bridge(success=False)
    duplicate_db = root/'duplicates.db'
    with sqlite3.connect(duplicate_db) as con:
        con.execute('CREATE TABLE work_items (task_id TEXT, summary TEXT, assignee TEXT, status TEXT, updated_at TEXT, completion_ref TEXT)')
        con.executemany('INSERT INTO work_items VALUES (?,?,?,?,?,?)', [('same','Example','demo-agent','open','v1',None)]*2)
    bridge(database=duplicate_db, success=False)
    unsafe_mapping = root/'unsafe-mapping.json'
    mapped = json.loads(mapping.read_text()); mapped['table'] = 'work_items; DROP TABLE work_items'
    unsafe_mapping.write_text(json.dumps(mapped)); bridge(mapfile=unsafe_mapping, success=False)
    checks.append('Committed WAL only, duplicate IDs, unmapped states, field bounds and SQL identifiers')

print(json.dumps({'passed': len(checks), 'checks': checks}))
