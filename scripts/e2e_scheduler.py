#!/usr/bin/env python3
"""Real binary + HTTP + CLI unified scheduled-action lifecycle tests across native and external JSON task modes."""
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
        self.tokens = {name: 'synthetic-e2e-' + name for name in ('admin', 'worker-a', 'worker-b', 'reader', 'planner')}
        admin_scopes = ['health:read', 'tasks:read', 'tasks:write', 'actions:read', 'actions:plan', 'actions:work', 'opportunities:read', 'opportunities:write', 'audit:read']
        self.policy = {'principals': [{'id': name, 'token_sha256': hashlib.sha256(token.encode()).hexdigest(),
                        'scopes': {s: 'allow' for s in (admin_scopes if name == 'admin' else ['actions:work', 'tasks:read'] if name.startswith('worker') else ['actions:plan', 'opportunities:read'] if name == 'planner' else ['actions:read'])}}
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
            sock.bind(('127.0.0.1', 0))
            self.port = sock.getsockname()[1]
        self.log = open(root/'server.log', 'a')
        self.start()

    def write_policy(self):
        (self.root/'policy.json').write_text(json.dumps(self.policy))

    def write_source(self):
        target = self.root/'canonical-tasks.json'
        temp = target.with_suffix('.tmp')
        temp.write_text(json.dumps(self.external))
        temp.replace(target)

    def start(self):
        self.proc = subprocess.Popen([binary, 'serve', '--workspace', str(self.root), '--port', str(self.port)], stdout=self.log, stderr=self.log)
        deadline = time.monotonic() + 10
        while time.monotonic() < deadline:
            assert self.proc.poll() is None, 'server exited'
            try:
                self.call('crm_status', {'section': 'capabilities'})
                return
            except (urllib.error.URLError, ConnectionError):
                time.sleep(.05)
        raise AssertionError('server startup timeout')

    def restart(self):
        self.proc.kill()
        self.proc.wait(timeout=5)
        self.start()

    def close(self):
        if self.proc and self.proc.poll() is None:
            self.proc.terminate()
            self.proc.wait(timeout=5)
        self.log.close()

    def raw(self, path, args, actor='admin'):
        headers = {'Content-Type': 'application/json'}
        if actor:
            headers['Authorization'] = 'Bearer ' + self.tokens[actor]
        req = urllib.request.Request(f'http://127.0.0.1:{self.port}' + path, json.dumps(args).encode(), headers)
        try:
            with urllib.request.urlopen(req, timeout=10) as response:
                return response.status, json.load(response)
        except urllib.error.HTTPError as error:
            body = error.read().decode()
            try:
                body = json.loads(body)
            except json.JSONDecodeError:
                pass
            return error.code, body

    def call(self, tool, args, actor='admin', error=None):
        status, result = self.raw('/api/tools/' + tool, args, actor)
        if error:
            assert status >= 400 and result['error']['code'] == error, (tool, status, result)
            return result
        assert status == 200 and result['ok'], (tool, status, result)
        return result['data']

    def cli(self, tool, args):
        env = os.environ.copy()
        env['CRM_AGENT_TOKEN'] = self.tokens['admin']
        result = subprocess.run([binary, 'call', '--workspace', str(self.root), '--tool', tool], input=json.dumps(args), text=True, capture_output=True, timeout=10, env=env)
        assert result.returncode == 0, result.stderr
        return json.loads(result.stdout)['data']

def wait_expired(until_str):
    main, _, fraction = until_str.rstrip('Z').partition('.')
    end = dt.datetime.strptime(main, '%Y-%m-%dT%H:%M:%S').replace(tzinfo=dt.timezone.utc, microsecond=int((fraction + '000000')[:6]))
    deadline = time.monotonic() + 5
    while dt.datetime.now(dt.timezone.utc) <= end:
        assert time.monotonic() < deadline, 'lease expiration timeout'
        time.sleep(.02)

def run_mode(root, mode):
    runtime = Runtime(root, mode)
    try:
        cap = runtime.call('crm_status', {'section': 'capabilities'})
        assert not cap['outbound_execution'] and cap['task_provider'] == ('native' if mode == 'native' else 'json')
        deal = runtime.call('crm_save_opportunity', {'key': 'deal', 'opportunity': {'title': 'E2E', 'stage': 'lead', 'currency': 'USD'}})['value']
        if mode == 'native':
            task = runtime.call('crm_tasks', {'op': 'save', 'key': 'task', 'task': {'title': 'Follow up', 'owner': 'robot', 'state': 'open'}})['value']
        else:
            task = runtime.call('crm_tasks', {'op': 'list'})['items'][0]
            runtime.call('crm_tasks', {'op': 'save', 'key': 'forbidden-copy', 'task': {'title': 'Duplicate', 'owner': 'robot', 'state': 'open'}}, error='operation_failed')

        ref = {'provider': cap['task_namespace'], 'id': task['id'], 'revision': task['revision']}
        base_plan = {'opportunity_id': deal['id'], 'channel': 'email', 'recipient': 'robot@example.test', 'body': 'Synthetic scheduled action', 'scheduled_for': utc(-1), 'max_attempts': 2, 'task': ref}
        source_before = (root/'canonical-tasks.json').read_bytes() if mode == 'json' else None

        future = dict(base_plan, scheduled_for=utc(3600))
        waiting = runtime.call('crm_actions', {'op': 'plan', 'key': 'future', 'plan': future})['value']
        assert runtime.call('crm_actions', {'op': 'claim', 'key': 'before-due', 'claim': {'lease_seconds': 1}}, 'worker-b')['value']['action'] is None
        runtime.call('crm_actions', {'op': 'cancel', 'key': 'cancel-future', 'cancel': {'id': waiting['id']}})
        checks.append(mode + ': due time enforced')

        sched = runtime.call('crm_actions', {'op': 'plan', 'key': 'schedule', 'plan': base_plan})['value']
        replay = runtime.call('crm_actions', {'op': 'plan', 'key': 'schedule', 'plan': base_plan})
        assert replay['replayed'] and replay['value'] == sched
        assert len(runtime.cli('crm_actions', {'op': 'list'})['items']) == 2

        if mode == 'json':
            (root/'canonical-tasks.json').write_text(json.dumps({'generated_at': utc()}))
            runtime.call('crm_actions', {'op': 'claim', 'key': 'malformed', 'claim': {'lease_seconds': 1}}, 'worker-b', 'source_unavailable')
            assert next(a for a in runtime.call('crm_actions', {'op': 'list'})['items'] if a['id'] == sched['id'])['state'] == 'scheduled'
            (root/'canonical-tasks.json').write_bytes(source_before)
            checks.append('json: malformed source preserves pending scheduled action')

        runtime.call('crm_actions', {'op': 'cancel', 'key': 'plan-only-cancel', 'cancel': {'id': sched['id']}}, 'planner', 'forbidden')
        checks.append(mode + ': cancellation requires actions:read scope')
        runtime.call('crm_actions', {'op': 'claim', 'key': 'deny', 'claim': {'lease_seconds': 1}}, actor='reader', error='forbidden')
        assert runtime.raw('/api/deals', {}, 'admin')[0] == 403
        assert runtime.raw('/api/tools/crm_status', {}, None)[0] == 401

        with concurrent.futures.ThreadPoolExecutor(2) as pool:
            claims = list(pool.map(lambda actor: (actor, runtime.call('crm_actions', {'op': 'claim', 'key': 'race', 'claim': {'lease_seconds': 1}}, actor)['value']['action']), ['worker-a', 'worker-b']))
        winners = [(actor, act) for actor, act in claims if act]
        assert len(winners) == 1, claims
        owner, lease = winners[0]
        other = 'worker-b' if owner == 'worker-a' else 'worker-a'
        runtime.call('crm_actions', {'op': 'activate', 'key': 'wrong-owner', 'activate': {'id': sched['id'], 'token': lease['lease_token']}}, other, 'lease_lost')
        assert all(not item.get('lease_token') for item in runtime.call('crm_actions', {'op': 'list'})['items']), 'list leaked lease token'

        runtime.restart()
        wait_expired(lease['lease_until'])
        new_lease = runtime.call('crm_actions', {'op': 'claim', 'key': 'reclaim', 'claim': {'lease_seconds': 10}}, other)['value']['action']
        assert new_lease['schedule_attempts'] == 2 and new_lease['lease_token'] != lease['lease_token']
        runtime.call('crm_actions', {'op': 'activate', 'key': 'stale-worker', 'activate': {'id': sched['id'], 'token': lease['lease_token']}}, owner, 'lease_lost')
        activate = {'id': sched['id'], 'token': new_lease['lease_token']}
        done = runtime.call('crm_actions', {'op': 'activate', 'key': 'finish', 'activate': activate}, other)['value']
        assert done['state'] == 'awaiting_approval'
        runtime.restart()
        assert runtime.call('crm_actions', {'op': 'activate', 'key': 'finish', 'activate': activate}, other)['replayed']
        runtime.call('crm_actions', {'op': 'activate', 'key': 'finish-new-key', 'activate': activate}, other, 'lease_lost')
        assert runtime.call('crm_tasks', {'op': 'list'})['items'][0]['state'] == 'open', 'activation mutated canonical task'
        if mode == 'json':
            assert source_before == (root/'canonical-tasks.json').read_bytes(), 'CRM wrote external tasks'
        checks.extend([mode + ': retry-safe scheduling', mode + ': concurrent exclusive claim', mode + ': hard-restart lease recovery', mode + ': stale-worker fencing', mode + ': transport permission enforcement'])

        # Canonical completion after claim cancels instead of activating.
        third = runtime.call('crm_actions', {'op': 'plan', 'key': 'schedule-3', 'plan': base_plan})['value']
        held = runtime.call('crm_actions', {'op': 'claim', 'key': 'claim-3', 'claim': {'lease_seconds': 20}}, 'worker-b')['value']['action']
        if mode == 'native':
            stale_task = task.copy()
            task['state'] = 'done'
            runtime.call('crm_tasks', {'op': 'save', 'key': 'complete-task', 'task': task})
            runtime.call('crm_tasks', {'op': 'save', 'key': 'stale-task-update', 'task': stale_task}, error='conflict')
        else:
            runtime.external['tasks'][0].update(state='done', revision='r2')
            runtime.external['generated_at'] = utc()
            runtime.write_source()
        result = runtime.call('crm_actions', {'op': 'activate', 'key': 'finish-3', 'activate': {'id': third['id'], 'token': held['lease_token']}}, 'worker-b')['value']
        assert result['state'] == 'canceled' and result['reason'] == 'task_changed'
        runtime.call('crm_actions', {'op': 'plan', 'key': 'stale-task', 'plan': base_plan}, error='task_changed')
        checks.append(mode + ': canonical completion blocks stale work')

        if mode == 'json':
            current = (root/'canonical-tasks.json').read_bytes()
            (root/'canonical-tasks.json').write_bytes(source_before)
            runtime.call('crm_tasks', {'op': 'list'}, error='source_unavailable')
            (root/'canonical-tasks.json').write_bytes(current)
            checks.append('json: snapshot regression rejected')
            runtime.external['generated_at'] = utc(-1000)
            runtime.write_source()
            runtime.call('crm_tasks', {'op': 'list'}, error='source_unavailable')
            checks.append('json: stale source fails closed')
        else:
            task = runtime.call('crm_tasks', {'op': 'list'})['items'][0]
            task['state'] = 'open'
            task = runtime.call('crm_tasks', {'op': 'save', 'key': 'reopen', 'task': task})['value']
            base_plan['task']['revision'] = task['revision']
            base_plan['max_attempts'] = 2
            retrying = runtime.call('crm_actions', {'op': 'plan', 'key': 'retry-plan', 'plan': base_plan})['value']
            held = runtime.call('crm_actions', {'op': 'claim', 'key': 'retry-claim', 'claim': {'lease_seconds': 10}}, 'worker-b')['value']['action']
            retry = runtime.call('crm_actions', {'op': 'retry', 'key': 'retry-1', 'retry': {'id': retrying['id'], 'token': held['lease_token'], 'reason': 'synthetic_transient'}}, 'worker-b')['value']
            assert retry['state'] == 'scheduled'
            wait_expired(retry['due'])
            held = runtime.call('crm_actions', {'op': 'claim', 'key': 'retry-again', 'claim': {'lease_seconds': 10}}, 'worker-b')['value']['action']
            failed = runtime.call('crm_actions', {'op': 'retry', 'key': 'permanent', 'retry': {'id': retrying['id'], 'token': held['lease_token'], 'reason': 'synthetic_failure'}}, 'worker-b')['value']
            assert failed['state'] == 'failed'
            checks.append('native: durable retry backoff and terminal failure')
    finally:
        runtime.close()

with tempfile.TemporaryDirectory(prefix='crm-scheduler-e2e-') as temp:
    for mode in ('native', 'json'):
        run_mode(pathlib.Path(temp)/mode, mode)
assert checks
print(json.dumps({'passed': len(checks), 'checks': checks}))
