#!/usr/bin/env python3
"""Multi-agent follow-through E2E through the real binary and per-agent tokens.

The CRM has no connectors. This script plays the host: it "ingests" a synthetic
meeting, extracts commitments with exact quotes, plans a message, relays an owner
approval through the separate approver identity, pretends to send through its own
connector and reports the receipt. Nothing leaves the machine."""
import json, pathlib, subprocess, sys, tempfile

binary = sys.argv[1]
repo = pathlib.Path(__file__).resolve().parents[1]
with tempfile.TemporaryDirectory(prefix='crm-followthrough-') as tmp:
    ws = pathlib.Path(tmp) / 'ws'
    subprocess.run([sys.executable, str(repo/'scripts/bootstrap.py'), '--workspace', str(ws), '--binary', binary,
                    '--agents', 'sdr:sdr,closer:sales,ops:crm_manager', '--no-worker'], check=True, capture_output=True, timeout=120)

    def call(agent, tool, args, ok=True):
        p = subprocess.run([sys.executable, str(repo/'scripts/launch.py'), '--workspace', str(ws), '--agent', agent, 'call', '--tool', tool],
                           input=json.dumps(args), capture_output=True, text=True, timeout=30)
        r = json.loads(p.stdout)
        assert r['ok'] == ok, (agent, tool, r)
        return r.get('data') if ok else r['error']

    def cmd(agent, key, op, field, payload, ok=True):
        d = call(agent, 'crm_execute_command', {'key': key, 'operation': op, field: payload}, ok)
        return d['value'] if ok else d

    deal = cmd('sdr', 'lead', 'save_opportunity', 'opportunity', {'title': 'Acme annual kickoff keynote', 'stage': 'lead', 'currency': 'BRL', 'amount_minor': 4500000})
    assert deal['owner'] == 'sdr'
    deal['stage'], deal['owner'] = 'qualified', 'closer'
    deal = cmd('sdr', 'handoff', 'save_opportunity', 'opportunity', deal)
    assert call('closer', 'crm_list_opportunities', {'owner': 'me'})['total'] == 1

    text = 'Marina: Gus will send the proposal with two dates by Friday.\nMarina: I will check budget approval with the CFO.'
    src = cmd('closer', 'src', 'record_source', 'source', {'kind': 'meeting', 'external_ref': 'host-meeting-001', 'occurred_at': '2026-12-02T15:00:00Z', 'language': 'en', 'text': text})
    ev = lambda q: [{'kind': 'source', 'id': src['id'], 'revision': src['revision'], 'quote': q}]
    bad = cmd('closer', 'bad', 'save_commitments', 'commitments', {'opportunity_id': deal['id'], 'source_id': src['id'], 'items': [{'owner': 'us', 'description': 'Send discount', 'confidence': .9, 'evidence': ev('a 30% discount')}]}, ok=False)
    assert bad['code'] == 'invalid_evidence'
    saved = cmd('closer', 'cm', 'save_commitments', 'commitments', {'opportunity_id': deal['id'], 'source_id': src['id'], 'items': [
        {'owner': 'us', 'description': 'Send proposal with two dates', 'due': '2999-12-31', 'confidence': .95, 'evidence': ev('send the proposal with two dates by Friday')},
        {'owner': 'them', 'owner_name': 'Marina', 'description': 'Check budget approval with CFO', 'confidence': .8, 'evidence': ev('check budget approval with the CFO')}]})
    ours = next(c for c in saved['created'] if c['owner'] == 'us')

    act = cmd('closer', 'plan', 'plan_action', 'action', {'opportunity_id': deal['id'], 'commitment_id': ours['id'], 'channel': 'email', 'recipient': 'marina@example.test', 'subject': 'Proposal', 'body': 'Hi Marina, proposal attached.'})
    assert act['state'] == 'awaiting_approval'
    grant = {'action_id': act['id'], 'payload_hash': act['payload_hash'], 'decision': 'approve', 'note': 'owner said yes'}
    assert cmd('closer', 'self', 'grant_approval', 'grant', grant, ok=False)['code'] == 'forbidden'
    cmd('approver', 'yes', 'grant_approval', 'grant', grant)
    disp = cmd('closer', 'go', 'begin_dispatch', 'dispatch', {'action_id': act['id'], 'payload_hash': act['payload_hash']})
    # Replaying the same key returns the same token instead of opening a second attempt.
    assert cmd('closer', 'go', 'begin_dispatch', 'dispatch', {'action_id': act['id'], 'payload_hash': act['payload_hash']})['dispatch_token'] == disp['dispatch_token']
    assert cmd('ops', 'go-again', 'begin_dispatch', 'dispatch', {'action_id': act['id'], 'payload_hash': act['payload_hash']}, ok=False)['code'] == 'forbidden'
    assert cmd('closer', 'go-again', 'begin_dispatch', 'dispatch', {'action_id': act['id'], 'payload_hash': act['payload_hash']}, ok=False)['code'] == 'already_dispatched'
    cmd('closer', 'out', 'record_outcome', 'outcome', {'action_id': act['id'], 'dispatch_token': disp['dispatch_token'], 'outcome': 'delivered', 'receipt_ref': 'host-connector:msg-42'})

    report = call('ops', 'crm_fulfillment', {})
    assert report['commitments'] == {'fulfilled_on_time': 1, 'open': 1}, report
    assert report['on_time_rate'] == 1 and report['actions'] == {'delivered': 1}, report
    assert call('ops', 'crm_list_commitments', {'state': 'open'})['total'] == 1
    print(json.dumps({'passed': True, 'on_time_rate': report['on_time_rate']}))
