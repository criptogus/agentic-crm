#!/usr/bin/env python3
"""Multi-agent follow-through E2E with GrokBot direct human approval, scheduled actions and strict mode."""
import json, pathlib, sqlite3, subprocess, sys, tempfile

binary = str(pathlib.Path(sys.argv[1]).resolve())
repo = pathlib.Path(__file__).resolve().parents[1]

with tempfile.TemporaryDirectory(prefix='crm-followthrough-') as tmp:
    ws = pathlib.Path(tmp) / 'ws'
    subprocess.run([binary, 'setup', '--workspace', str(ws),
                    '--agents', 'sdr:sdr,closer:sales,ops:crm_manager,sales.eu:sales,approver:approver', '--no-worker'],
                   check=True, capture_output=True, timeout=120)

    def call(agent, tool, args, ok=True):
        tok = ws / 'tokens' / f'{agent}.token'
        p = subprocess.run([str(ws/'bin/crm'), 'call', '--workspace', str(ws), '--token-file', str(tok), '--tool', tool],
                           input=json.dumps(args), capture_output=True, text=True, timeout=30)
        r = json.loads(p.stdout)
        assert r['ok'] == ok, (agent, tool, r)
        return r.get('data') if ok else r['error']

    checks = []
    assert call('sales.eu', 'crm_status', {'section': 'whoami'})['actor'] == 'sales.eu'
    checks.append('safe dotted agent ID setups and launches without Python')

    deal = call('sdr', 'crm_save_opportunity', {'key': 'lead', 'opportunity': {'title': 'Acme annual kickoff keynote', 'stage': 'lead', 'currency': 'BRL', 'amount_minor': 4500000}})['value']
    assert deal['owner'] == 'sdr'
    deal['stage'], deal['owner'] = 'qualified', 'closer'
    handoff = dict(deal)
    deal = call('sdr', 'crm_save_opportunity', {'key': 'handoff', 'opportunity': deal})['value']
    before = len(call('ops', 'crm_events', {'audit_all': True, 'limit': 100})['events'])
    assert call('sdr', 'crm_save_opportunity', {'key': 'handoff', 'opportunity': handoff})['value'] == deal
    assert len(call('ops', 'crm_events', {'audit_all': True, 'limit': 100})['events']) == before
    assert call('sdr', 'crm_save_opportunity', {'key': 'fresh-handoff', 'opportunity': handoff}, ok=False)['code'] == 'forbidden'
    checks.append('handoff replay across processes preserves result without duplicate event')

    policy_path = ws / 'policy.json'
    policy = json.loads(policy_path.read_text())
    for principal in policy['principals']:
        if principal['id'] == 'sdr':
            principal['scopes']['opportunities:write'] = 'deny'
    policy_path.write_text(json.dumps(policy))
    assert call('sdr', 'crm_save_opportunity', {'key': 'handoff', 'opportunity': handoff}, ok=False)['code'] == 'forbidden'
    for principal in policy['principals']:
        if principal['id'] == 'sdr':
            principal['scopes'].pop('opportunities:write')
    policy_path.write_text(json.dumps(policy))
    checks.append('revoked tool scope still blocks historical handoff replay')

    assert call('closer', 'crm_list_opportunities', {'owner': 'me'})['total'] == 1

    text = 'Marina: Gus will send the proposal with two dates by Friday.\nMarina: I will check budget approval with the CFO.'
    src = call('closer', 'crm_sources', {'op': 'record', 'key': 'src', 'source': {'kind': 'meeting', 'external_ref': 'host-meeting-001', 'opportunity_id': deal['id'], 'occurred_at': '2026-12-02T15:00:00Z', 'language': 'en', 'text': text}})['value']
    ev = lambda q: [{'kind': 'source', 'id': src['id'], 'revision': src['revision'], 'quote': q}]
    bad = call('closer', 'crm_commitments', {'op': 'save', 'key': 'bad', 'save': {'opportunity_id': deal['id'], 'source_id': src['id'], 'items': [{'owner': 'us', 'description': 'Send discount', 'confidence': .9, 'evidence': ev('a 30% discount')}]}}, ok=False)
    assert bad['code'] == 'invalid_evidence'
    saved = call('closer', 'crm_commitments', {'op': 'save', 'key': 'cm', 'save': {'opportunity_id': deal['id'], 'source_id': src['id'], 'items': [
        {'owner': 'us', 'description': 'Send proposal with two dates', 'due': '2999-12-31', 'confidence': .95, 'evidence': ev('send the proposal with two dates by Friday')},
        {'owner': 'them', 'owner_name': 'Marina', 'description': 'Check budget approval with CFO', 'confidence': .8, 'evidence': ev('check budget approval with the CFO')}
    ]}})['value']
    ours = next(c for c in saved['created'] if c['owner'] == 'us')

    act = call('closer', 'crm_actions', {'op': 'plan', 'key': 'plan', 'plan': {'opportunity_id': deal['id'], 'commitment_id': ours['id'], 'channel': 'telegram', 'recipient': '@marina', 'subject': 'Proposal', 'body': 'Hi Marina, proposal attached.'}})['value']
    assert act['state'] == 'awaiting_approval'
    # GrokBot direct human approval requires recording the human's confirmation note.
    assert call('closer', 'crm_actions', {'op': 'approve', 'key': 'no-note', 'approve': {'action_id': act['id'], 'payload_hash': act['payload_hash'], 'decision': 'approve'}}, ok=False)['code'] == 'approval_required'
    call('closer', 'crm_actions', {'op': 'approve', 'key': 'human-yes', 'approve': {'action_id': act['id'], 'payload_hash': act['payload_hash'], 'decision': 'approve', 'note': 'Human approved directly in GrokBot'}})

    disp = call('closer', 'crm_actions', {'op': 'dispatch', 'key': 'go', 'dispatch': {'action_id': act['id'], 'payload_hash': act['payload_hash']}})['value']
    replay = call('closer', 'crm_actions', {'op': 'dispatch', 'key': 'go', 'dispatch': {'action_id': act['id'], 'payload_hash': act['payload_hash']}})['value']
    assert disp['send_authorized'] and not replay['send_authorized'] and replay['dispatch_token'] == disp['dispatch_token']
    assert call('ops', 'crm_actions', {'op': 'dispatch', 'key': 'go-again', 'dispatch': {'action_id': act['id'], 'payload_hash': act['payload_hash']}}, ok=False)['code'] == 'forbidden'
    assert call('closer', 'crm_actions', {'op': 'dispatch', 'key': 'go-again', 'dispatch': {'action_id': act['id'], 'payload_hash': act['payload_hash']}}, ok=False)['code'] == 'already_dispatched'

    call('closer', 'crm_actions', {'op': 'outcome', 'key': 'uncertain', 'outcome': {'action_id': act['id'], 'dispatch_token': disp['dispatch_token'], 'outcome': 'unknown'}})
    with sqlite3.connect(ws / 'crm.db') as db:
        db.execute("UPDATE actions SET payload=json_set(payload,'$.approval_expires_at','2000-01-01T00:00:00Z') WHERE id=?", (act['id'],))
    call('closer', 'crm_actions', {'op': 'outcome', 'key': 'out', 'outcome': {'action_id': act['id'], 'dispatch_token': disp['dispatch_token'], 'outcome': 'delivered', 'receipt_ref': 'tg:msg-42'}})

    report = call('ops', 'crm_reports', {'kind': 'fulfillment'})
    assert report['commitments'] == {'fulfilled_on_time': 1, 'open': 1}, report
    assert report['on_time_rate'] == 1 and report['actions'] == {'delivered': 1}, report
    checks.append('GrokBot direct human approval, single dispatch, replay suppression and expired-unknown reconciliation')

    # Verify strict require_separate_approver mode too.
    config_path = ws / 'config.json'
    config = json.loads(config_path.read_text())
    config['execution'] = {'require_separate_approver': True}
    config_path.write_text(json.dumps(config))
    strict_act = call('closer', 'crm_actions', {'op': 'plan', 'key': 'strict-plan', 'plan': {'opportunity_id': deal['id'], 'channel': 'x', 'recipient': '@marina', 'body': 'Strict mode check'}})['value']
    assert call('closer', 'crm_actions', {'op': 'approve', 'key': 'strict-self', 'approve': {'action_id': strict_act['id'], 'payload_hash': strict_act['payload_hash'], 'decision': 'approve', 'note': 'human yes'}}, ok=False)['code'] == 'forbidden'
    call('approver', 'crm_actions', {'op': 'approve', 'key': 'strict-approver', 'approve': {'action_id': strict_act['id'], 'payload_hash': strict_act['payload_hash'], 'decision': 'approve', 'note': 'approved by separate principal'}})
    checks.append('optional require_separate_approver enforces two-identity approval separation')

    #Unsafe agent IDs rejected before creating workspace files.
    for index, agent_id in enumerate(['../escape', '/absolute', 'bad/name', 'bad\\name', 'a' * 65]):
        target = pathlib.Path(tmp) / ('rejected-' + str(index))
        rejected = subprocess.run([binary, 'setup', '--workspace', str(target), '--agents', agent_id + ':sdr', '--no-worker'], capture_output=True, text=True, timeout=30)
        assert rejected.returncode != 0 and not target.exists(), agent_id
        rejected = subprocess.run([sys.executable, str(repo/'scripts/launch.py'), '--workspace', str(ws), '--agent', agent_id, 'call', '--tool', 'crm_status'], capture_output=True, text=True, timeout=30)
        assert rejected.returncode != 0 and 'Invalid agent ID' in rejected.stderr
    checks.append('unsafe agent paths rejected before creating files or reading tokens')

    assert checks
    print(json.dumps({'passed': len(checks), 'checks': checks, 'on_time_rate': report['on_time_rate']}))
