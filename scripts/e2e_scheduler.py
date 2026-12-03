#!/usr/bin/env python3
"""Real binary + HTTP + CLI lifecycle tests. Synthetic temporary workspaces only."""
import concurrent.futures
import datetime as dt
import hashlib
import json
import os
import pathlib
import socket
import subprocess
import sys
import tempfile
import time
import urllib.error
import urllib.request

binary = str(pathlib.Path(sys.argv[1]).resolve())
checks = []

def utc(offset=0):
    return (dt.datetime.now(dt.timezone.utc) + dt.timedelta(seconds=offset)).isoformat()

class Runtime:
    def __init__(self, root, mode):
        self.root, self.mode, self.proc = root, mode, None
        subprocess.run([binary, 'init', '--workspace', str(root)], check=True, capture_output=True)
        self.tokens = {name: 'synthetic-e2e-' + name for name in ('admin', 'worker-a', 'worker-b', 'reader', 'writer')}
        scopes = ['tasks:read', 'tasks:write', 'jobs:read', 'jobs:write', 'jobs:work', 'drafts:read', 'drafts:write', 'opportunities:write', 'audit:read']
        self.policy = {'principals': [{'id': name, 'token_sha256': hashlib.sha256(token.encode()).hexdigest(),
                        'scopes': {s: 'allow' for s in (scopes if name == 'admin' else ['jobs:work', 'tasks:read', 'drafts:write'] if name.startswith('worker') else ['jobs:write'] if name == 'writer' else ['jobs:read'])}}
                       for name, token in self.tokens.items()]}
        self.write_policy()
        cfg = json.loads((root/'config.json').read_text())
        if mode == 'json':
            cfg['mode'] = 'markdown'
            cfg['tasks'] = {'mode': 'json', 'path': 'canonical-tasks.json', 'namespace': 'external-ops', 'max_age_seconds': 60}
            (root/'config.json').write_text(json.dumps(cfg))
            self.external = {'generated_at': utc(), 'tasks': [{'id': 'canonical-42', 'title': 'Follow up', 'owner': 'source-owner', 'state': 'open', 'revision': 'r1'}]}
            self.write_source()
        with socket.socket() as sock:
            sock.bind(('127.0.0.1', 0)); self.port = sock.getsockname()[1]
        self.log = open(root/'server.log', 'a')
        self.start()
    def write_policy(self):
        (self.root/'policy.json').write_text(json.dumps(self.policy))
    def write_source(self):
        target = self.root/'canonical-tasks.json'
        temp = target.with_suffix('.tmp'); temp.write_text(json.dumps(self.external)); temp.replace(target)
    def start(self):
        self.proc = subprocess.Popen([binary, 'serve', '--workspace', str(self.root), '--port', str(self.port)], stdout=self.log, stderr=self.log)
        deadline = time.monotonic()+10
        while time.monotonic() < deadline:
            assert self.proc.poll() is None, 'server exited'
            try:
                self.call('crm_capabilities', {})
                return
            except (urllib.error.URLError, ConnectionError):
                time.sleep(.05)
        raise AssertionError('server startup timeout')
    def restart(self):
        self.proc.kill(); self.proc.wait(timeout=5); self.start()
    def close(self):
        if self.proc and self.proc.poll() is None:
            self.proc.terminate(); self.proc.wait(timeout=5)
        self.log.close()
    def raw(self, path, args, actor='admin'):
        headers = {'Content-Type': 'application/json'}
        if actor: headers['Authorization'] = 'Bearer '+self.tokens[actor]
        req = urllib.request.Request(f'http://127.0.0.1:{self.port}'+path, json.dumps(args).encode(), headers)
        try:
            with urllib.request.urlopen(req, timeout=10) as response: return response.status, json.load(response)
        except urllib.error.HTTPError as error:
            body = error.read().decode()
            try: body = json.loads(body)
            except json.JSONDecodeError: pass
            return error.code, body
    def call(self, tool, args, actor='admin', error=None):
        status, result = self.raw('/api/tools/'+tool, args, actor)
        if error:
            assert status >= 400 and result['error']['code'] == error, (tool, status, result)
            return result
        assert status == 200 and result['ok'], (tool, status, result)
        return result['data']
    def command(self, key, operation, field, payload, actor='admin', error=None):
        return self.call('crm_execute_command', {'key': key, 'operation': operation, field: payload}, actor, error)
    def cli(self, tool, args):
        env = os.environ.copy(); env['CRM_AGENT_TOKEN'] = self.tokens['admin']
        result = subprocess.run([binary, 'call', '--workspace', str(self.root), '--tool', tool], input=json.dumps(args), text=True, capture_output=True, timeout=10, env=env)
        assert result.returncode == 0, result.stderr
        return json.loads(result.stdout)['data']

def wait_expired(lease):
    main, _, fraction = lease['lease_until'].rstrip('Z').partition('.')
    end = dt.datetime.strptime(main, '%Y-%m-%dT%H:%M:%S').replace(tzinfo=dt.timezone.utc, microsecond=int((fraction+'000000')[:6]))
    deadline = time.monotonic()+5
    while dt.datetime.now(dt.timezone.utc) <= end:
        assert time.monotonic() < deadline, 'lease expiration timeout'
        time.sleep(.02)

def run_mode(root, mode):
    runtime = Runtime(root, mode)
    try:
        cap = runtime.call('crm_capabilities', {})
        assert cap['scheduler'] and not cap['outbound_execution'] and cap['task_provider'] == ('native' if mode == 'native' else 'json')
        deal = runtime.command('deal', 'save_opportunity', 'opportunity', {'title': 'E2E', 'stage': 'lead', 'currency': 'USD'})['value']
        if mode == 'native':
            task = runtime.command('task', 'save_task', 'task', {'title': 'Follow up', 'owner': 'robot', 'state': 'open'})['value']
        else:
            task = runtime.call('crm_list_tasks', {})['items'][0]
            runtime.command('forbidden-task-copy', 'save_task', 'task', {'title': 'Duplicate', 'owner': 'robot', 'state': 'open'}, error='operation_failed')
        ref = {'provider': cap['task_namespace'], 'id': task['id'], 'revision': task['revision']}
        schedule = {'task': ref, 'due': utc(-1), 'max_attempts': 2, 'draft': {'deal_id': deal['id'], 'recipient': 'robot@example.test', 'body': 'Synthetic scheduled draft'}}
        source_before = (root/'canonical-tasks.json').read_bytes() if mode == 'json' else None
        future = dict(schedule, due=utc(3600))
        waiting = runtime.command('future', 'schedule_job', 'schedule', future)['value']
        assert runtime.command('before-due', 'claim_job', 'claim', {'lease_seconds': 1}, 'worker-b')['value']['job'] is None
        runtime.command('cancel-future', 'cancel_job', 'cancel', {'id': waiting['id']})
        checks.append(mode+': due time enforced')
        job = runtime.command('schedule', 'schedule_job', 'schedule', schedule)['value']
        replay = runtime.command('schedule', 'schedule_job', 'schedule', schedule)
        assert replay['replayed'] and replay['value'] == job
        assert len(runtime.cli('crm_list_jobs', {})['items']) == 2
        if mode == 'json':
            (root/'canonical-tasks.json').write_text(json.dumps({'generated_at':utc()}))
            runtime.command('malformed-source', 'claim_job', 'claim', {'lease_seconds':1}, 'worker-b', 'source_unavailable')
            assert next(j for j in runtime.call('crm_list_jobs', {})['items'] if j['id']==job['id'])['state']=='pending'
            (root/'canonical-tasks.json').write_bytes(source_before)
            checks.append('json: malformed source preserves pending work')
        runtime.command('write-only-cancel', 'cancel_job', 'cancel', {'id':job['id']}, 'writer', 'forbidden')
        checks.append(mode+': cancellation cannot bypass job read scope')
        runtime.command('deny', 'claim_job', 'claim', {'lease_seconds': 1}, actor='reader', error='forbidden')
        assert runtime.raw('/api/deals', {}, 'admin')[0] == 403
        assert runtime.raw('/api/tools/crm_capabilities', {}, None)[0] == 401
        with concurrent.futures.ThreadPoolExecutor(2) as pool:
            claims = list(pool.map(lambda actor: (actor, runtime.command('race', 'claim_job', 'claim', {'lease_seconds': 1}, actor)['value']['job']), ['worker-a', 'worker-b']))
        winners = [(actor, job) for actor, job in claims if job]
        assert len(winners) == 1, claims
        owner, lease = winners[0]
        other = 'worker-b' if owner == 'worker-a' else 'worker-a'
        runtime.command('wrong-owner', 'finish_job', 'finish', {'id': job['id'], 'token': lease['lease_token']}, other, 'lease_lost')
        assert all(not item.get('lease_token') for item in runtime.call('crm_list_jobs', {})['items']), 'list leaked lease token'
        runtime.restart()  # Hard kill the service with an outstanding lease.
        wait_expired(lease)
        new_lease = runtime.command('reclaim', 'claim_job', 'claim', {'lease_seconds': 10}, other)['value']['job']
        assert new_lease['attempts'] == 2 and new_lease['lease_token'] != lease['lease_token']
        runtime.command('stale-worker', 'finish_job', 'finish', {'id': job['id'], 'token': lease['lease_token']}, owner, 'lease_lost')
        finish = {'id': job['id'], 'token': new_lease['lease_token']}
        done = runtime.command('finish', 'finish_job', 'finish', finish, other)['value']
        assert done['state'] == 'succeeded' and done['draft_id']
        runtime.restart()
        assert runtime.command('finish', 'finish_job', 'finish', finish, other)['replayed']
        runtime.command('finish-new-key', 'finish_job', 'finish', finish, other, 'lease_lost')
        assert len(runtime.call('crm_list_drafts', {})['items']) == 1
        assert runtime.call('crm_list_tasks', {})['items'][0]['state'] == 'open', 'draft completion mutated canonical task'
        if mode == 'json': assert source_before == (root/'canonical-tasks.json').read_bytes(), 'CRM wrote external tasks'
        checks.extend([mode+': retry-safe scheduling', mode+': concurrent exclusive claim', mode+': hard-restart lease recovery', mode+': stale-worker fencing', mode+': exactly one local draft', mode+': transport permission enforcement'])
        # Revoke execution authority while a lease is held; next server startup loads revocation.
        second = runtime.command('schedule-2', 'schedule_job', 'schedule', schedule)['value']
        held = runtime.command('claim-2', 'claim_job', 'claim', {'lease_seconds': 20}, 'worker-a')['value']['job']
        for principal in runtime.policy['principals']:
            if principal['id'] == 'worker-a': principal['scopes']['drafts:write'] = 'deny'
        runtime.write_policy(); runtime.restart()
        runtime.command('revoked-finish', 'finish_job', 'finish', {'id': second['id'], 'token': held['lease_token']}, 'worker-a', 'forbidden')
        runtime.command('cancel-2', 'cancel_job', 'cancel', {'id': second['id']})
        checks.append(mode+': revoked execution scope')
        # Canonical completion after claim must cancel instead of preparing a draft.
        third = runtime.command('schedule-3', 'schedule_job', 'schedule', schedule)['value']
        held = runtime.command('claim-3', 'claim_job', 'claim', {'lease_seconds': 20}, 'worker-b')['value']['job']
        if mode == 'native':
            stale_task = task.copy()
            task['state'] = 'done'
            runtime.command('complete-task', 'save_task', 'task', task)
            runtime.command('stale-task-update', 'save_task', 'task', stale_task, error='conflict')
        else:
            runtime.external['tasks'][0].update(state='done', revision='r2')
            runtime.external['generated_at'] = utc(); runtime.write_source()
        result = runtime.command('finish-3', 'finish_job', 'finish', {'id': third['id'], 'token': held['lease_token']}, 'worker-b')['value']
        assert result['state'] == 'canceled' and result['reason'] == 'task_changed'
        runtime.command('stale-task', 'schedule_job', 'schedule', schedule, error='task_changed')
        assert len(runtime.call('crm_list_drafts', {})['items']) == 1
        checks.append(mode+': canonical completion blocks stale work')
        if mode == 'json':
            # Replaying a still-fresh older snapshot must not revive completed work.
            current = (root/'canonical-tasks.json').read_bytes()
            (root/'canonical-tasks.json').write_bytes(source_before)
            runtime.call('crm_list_tasks', {}, error='source_unavailable')
            runtime.command('rollback-source', 'schedule_job', 'schedule', schedule, error='source_unavailable')
            (root/'canonical-tasks.json').write_bytes(current)
            checks.append('json: snapshot regression rejected')
            runtime.external['generated_at'] = utc(-1000); runtime.write_source()
            runtime.call('crm_list_tasks', {}, error='source_unavailable')
            runtime.command('stale-source', 'schedule_job', 'schedule', schedule, error='source_unavailable')
            checks.append('json: stale source fails closed')
            cfg = json.loads((root/'config.json').read_text()); cfg.pop('tasks')
            (root/'config.json').write_text(json.dumps(cfg)); runtime.restart()
            assert runtime.call('crm_capabilities', {})['task_provider'] == 'disabled'
            runtime.command('no-fallback', 'save_task', 'task', {'title':'Must not duplicate','owner':'robot','state':'open'}, error='operation_failed')
            checks.append('json: no implicit native task fallback')
        else:
            # Bounded attempts also cover workers that crash without reporting failure.
            task = runtime.call('crm_list_tasks', {})['items'][0];task['state']='open'
            task = runtime.command('reopen', 'save_task', 'task', task)['value']
            schedule['task']['revision'] = task['revision'];schedule['max_attempts'] = 1
            exhausted = runtime.command('last-attempt', 'schedule_job', 'schedule', schedule)['value']
            held = runtime.command('claim-last', 'claim_job', 'claim', {'lease_seconds': 1}, 'worker-b')['value']['job']
            wait_expired(held)
            assert runtime.command('exhaust', 'claim_job', 'claim', {'lease_seconds': 1}, 'worker-b')['value']['job'] is None
            states = {j['id']:j['state'] for j in runtime.call('crm_list_jobs', {})['items']}
            assert states[exhausted['id']] == 'failed'
            checks.append('native: crashed workers exhaust bounded attempts')
            schedule['max_attempts'] = 2
            retrying = runtime.command('retry-plan', 'schedule_job', 'schedule', schedule)['value']
            held = runtime.command('retry-claim', 'claim_job', 'claim', {'lease_seconds': 10}, 'worker-b')['value']['job']
            retry = runtime.command('retry', 'retry_job', 'retry', {'id': retrying['id'], 'token': held['lease_token'], 'reason': 'synthetic_transient'}, 'worker-b')['value']
            assert retry['state'] == 'pending'
            assert runtime.command('backoff', 'claim_job', 'claim', {'lease_seconds': 10}, 'worker-b')['value']['job'] is None
            wait_expired({'lease_until':retry['due']})
            held = runtime.command('retry-again', 'claim_job', 'claim', {'lease_seconds': 10}, 'worker-b')['value']['job']
            failed = runtime.command('permanent', 'retry_job', 'retry', {'id': retrying['id'], 'token': held['lease_token'], 'reason': 'synthetic_failure'}, 'worker-b')['value']
            assert failed['state'] == 'failed'
            checks.append('native: durable retry backoff and terminal failure')
    finally:
        runtime.close()

with tempfile.TemporaryDirectory(prefix='crm-scheduler-e2e-') as temp:
    for mode in ('native', 'json'):
        run_mode(pathlib.Path(temp)/mode, mode)
assert checks
print(json.dumps({'passed': len(checks), 'checks': checks}))
