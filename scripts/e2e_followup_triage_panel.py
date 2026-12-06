#!/usr/bin/env python3
"""Follow-up task closure, identity triage queue and single panel E2E.

Synthetic workspace only: follow-up done/archived guards, triage owner/SLA/
question/dedupe/resolve-without-merge, and the panel aggregate over the real
binary through the CLI.
"""
import json, pathlib, subprocess, sys, tempfile

binary = str(pathlib.Path(sys.argv[1]).resolve())

with tempfile.TemporaryDirectory(prefix='crm-followup-triage-panel-') as tmp:
    ws = pathlib.Path(tmp) / 'ws'
    subprocess.run([binary, 'setup', '--workspace', str(ws),
                    '--agents', 'finder:lead_gen,closer:sales,ops:crm_manager', '--no-worker'],
                   check=True, capture_output=True, timeout=120)

    def call(agent, tool, args, ok=True):
        tok = ws / 'tokens' / f'{agent}.token'
        p = subprocess.run([str(ws/'bin/crm'), 'call', '--workspace', str(ws),
                            '--token-file', str(tok), '--tool', tool],
                           input=json.dumps(args), capture_output=True, text=True, timeout=30)
        r = json.loads(p.stdout)
        assert r['ok'] == ok, (agent, tool, r)
        return r.get('data') if ok else r['error']

    checks = []
    call('finder', 'crm_save_entity', {'key': 'e1', 'entity': {'kind': 'person', 'name': 'Ana Example',
         'metadata': {'tier': 'key-account', 'email': 'ana@example.test'}}})
    call('closer', 'crm_save_opportunity', {'key': 'o1', 'opportunity': {
        'title': 'Acme pilot', 'stage': 'lead', 'currency': 'USD', 'amount_minor': 100000}})

    task = call('closer', 'crm_tasks', {'op': 'save', 'key': 'fu1', 'task': {
        'title': 'Call Ana Example', 'state': 'open', 'owner': 'closer',
        'kind': 'follow_up', 'due': '2000-01-01T00:00:00Z'}})['value']
    bad = dict(task, state='done')
    call('closer', 'crm_tasks', {'op': 'save', 'key': 'fu1-bad', 'task': bad}, ok=False)
    done = call('closer', 'crm_tasks', {'op': 'save', 'key': 'fu1-done', 'task': dict(
        task, state='done', completed_at='2026-01-01T00:00:00Z', evidence_ref='msg-42')})['value']
    assert done['state'] == 'done' and done['evidence_ref'] == 'msg-42'
    second = call('closer', 'crm_tasks', {'op': 'save', 'key': 'fu2', 'task': {
        'title': 'Send catalog', 'state': 'open', 'owner': 'closer', 'kind': 'follow_up'}})['value']
    call('closer', 'crm_tasks', {'op': 'save', 'key': 'fu2-bad', 'task': dict(
        second, state='archived', archived_at='2026-01-02T00:00:00Z')}, ok=False)
    archived = call('closer', 'crm_tasks', {'op': 'save', 'key': 'fu2-archive', 'task': dict(
        second, state='archived', archived_at='2026-01-02T00:00:00Z',
        archive_reason='Contact asked to pause')})['value']
    assert archived['archive_reason'] == 'Contact asked to pause'
    checks.append('follow-up done requires date+evidence; archived requires date+per-item reason')

    call('closer', 'crm_contacts', {'op': 'triage_add', 'key': 't-bad', 'triage': {
        'ref': 'fair:1', 'name': 'Alex Example'}}, ok=False)
    item = call('closer', 'crm_contacts', {'op': 'triage_add', 'key': 't1', 'triage': {
        'ref': 'fair:1', 'name': 'Alex Example', 'owner': 'ops',
        'question': 'Is this the Alex from Acme or from Beta?'}})['value']
    assert item['owner'] == 'ops' and item['due_at'] and item['state'] == 'open'
    again = call('closer', 'crm_contacts', {'op': 'triage_add', 'key': 't1-again', 'triage': {
        'ref': 'fair:1', 'name': 'Alex Example', 'question': 'Same person?'}})['value']
    assert again['id'] == item['id'] and again['deduped'] is True
    queue = call('ops', 'crm_contacts', {'op': 'triage_list'})
    assert queue['total'] == 1 and queue['summary']['open_by_owner'] == {'ops': 1}
    resolved = call('ops', 'crm_contacts', {'op': 'triage_resolve', 'key': 't1-resolve', 'resolve': {
        'id': item['id'], 'expected_version': item['version'], 'outcome': 'dismissed',
        'resolution': 'Badge scan of a booth visitor with no business contact'}})['value']
    assert resolved['state'] == 'dismissed'
    assert call('ops', 'crm_contacts', {'op': 'merges'})['merges'] == []
    checks.append('triage keeps owner, SLA deadline and question; dedupes by ref; resolving merges nothing')

    panel = call('ops', 'crm_reports', {'kind': 'panel', 'days': 30})
    assert panel['digest']['open_pipeline'], panel
    assert panel['follow_ups']['done'] == 1 and panel['follow_ups']['archived'] == 1
    assert panel['follow_ups']['completion_rate'] == 0.5
    assert panel['triage']['dismissed'] == 1 and panel['triage']['open'] == 0
    assert panel['tiers'] == [{'tier': 'key-account', 'entities': 1}], panel['tiers']
    checks.append('panel aggregates digest, pipeline, tiers, follow-up rate and triage in one read')

    print(json.dumps({'checks': checks, 'passed': len(checks)}))
