#!/usr/bin/env python3
"""Multi-agent follow-through E2E: owner approval credential, autonomous mode, legacy chat approval, scheduled actions and strict mode."""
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
    # Approval mode (default): agents cannot record a human's yes; only the owner's approver credential can.
    for agent in ('closer', 'ops'):
        assert call(agent, 'crm_actions', {'op': 'approve', 'key': 'agent-yes-' + agent, 'approve': {'action_id': act['id'], 'payload_hash': act['payload_hash'], 'decision': 'approve', 'note': 'Human said yes in chat'}}, ok=False)['code'] == 'forbidden'
    assert call('closer', 'crm_actions', {'op': 'dispatch', 'key': 'too-early', 'dispatch': {'action_id': act['id'], 'payload_hash': act['payload_hash']}}, ok=False)['code'] in ('approval_required', 'forbidden')
    call('approver', 'crm_actions', {'op': 'approve', 'key': 'human-yes', 'approve': {'action_id': act['id'], 'payload_hash': act['payload_hash'], 'decision': 'approve', 'note': 'Owner approved in the owner console'}})
    assert call('approver', 'crm_status', {'section': 'capabilities'})['approval_policy']['approved_by'] == 'owner_approver_credential'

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
    assert report['delivery_evidence']=={'agent_reported':1,'historical_reported':0,'missing_receipt':0,'provider_confirmed':0}
    assert report['on_time_rate'] == 1 and report['actions'] == {'delivered': 1}, report
    checks.append('owner-credential approval, agents denied, single dispatch, replay suppression and expired-unknown reconciliation')

    config_path = ws / 'config.json'
    config = json.loads(config_path.read_text())

    # Autonomous mode: agents send alone, except always_ask channels.
    config['execution'] = {'mode': 'autonomous', 'always_ask': ['linkedin']}
    config_path.write_text(json.dumps(config))
    auto = call('closer', 'crm_actions', {'op': 'plan', 'key': 'auto-plan', 'plan': {'opportunity_id': deal['id'], 'channel': 'email', 'recipient': 'marina@example.test', 'body': 'Autonomous check'}})['value']
    assert auto['state'] == 'ready' and not auto['needs_approval'], auto
    assert auto['approval']['basis'] == 'rule' and auto['approval']['rule_ref'] == 'execution.mode=autonomous' and auto['approval']['payload_hash'] == auto['payload_hash'], auto
    auto_disp = call('closer', 'crm_actions', {'op': 'dispatch', 'key': 'auto-go', 'dispatch': {'action_id': auto['id'], 'payload_hash': auto['payload_hash']}})['value']
    call('closer', 'crm_actions', {'op': 'outcome', 'key': 'auto-unk', 'outcome': {'action_id': auto['id'], 'dispatch_token': auto_disp['dispatch_token'], 'outcome': 'unknown', 'detail': 'provider timeout'}})
    blocked = call('closer', 'crm_actions', {'op': 'plan', 'key': 'auto-replacement', 'plan': {'opportunity_id': deal['id'], 'channel': 'email', 'recipient': 'marina@example.test', 'body': 'Autonomous check'}}, ok=False)
    assert blocked['code'] == 'outcome_unknown', blocked
    call('closer', 'crm_actions', {'op': 'outcome', 'key': 'auto-reconcile', 'outcome': {'action_id': auto['id'], 'dispatch_token': auto_disp['dispatch_token'], 'outcome': 'failed', 'detail': 'provider confirms not sent'}})
    # The disposable signing key stands in for a separate trusted verifier.
    import hashlib, base64
    key=pathlib.Path(tmp)/'fixture.pem'
    def openssl(*args,data=None):
        return subprocess.run(['openssl',*args],input=data,check=True,capture_output=True,timeout=20).stdout
    openssl('genrsa','-out',str(key),'2048')
    public=base64.b64encode(openssl('rsa','-in',str(key),'-pubout','-outform','DER')).decode()
    def trust(enabled):
        config['execution']['email_verifier_spki_base64']=public if enabled else ''
        config_path.write_text(json.dumps(config))
    def email_fixture(i,receipt='fixture:mail:1'):
        action=call('closer','crm_actions',dict(op='plan',key='event-plan'+i,plan=dict(
            opportunity_id=deal['id'],channel='email',recipient='synthetic@example.test',body='Synthetic '+i)))['value']
        grant=call('closer','crm_actions',dict(op='dispatch',key='event-dispatch'+i,
            dispatch=dict(action_id=action['id'],payload_hash=action['payload_hash'])))['value']
        assert grant['send_authorized']
        token=grant['dispatch_token']
        sha=lambda s:hashlib.sha256(s.encode()).hexdigest()
        message='\n'.join(['crm-email-delivered-v1',action['id'],action['payload_hash'],sha(token),sha(receipt)])
        signature=openssl('dgst','-sha256','-sign',str(key),data=message.encode())
        event=dict(version=1,status='delivered',action_id=action['id'],payload_hash=action['payload_hash'],
                   token_sha256=sha(token),receipt_ref=receipt,email_proof=base64.b64encode(signature).decode())
        def adapt(data):
            return subprocess.run([sys.executable,str(repo/'scripts/email_receipt.py')],
                input=json.dumps(dict(event=data,grant=grant)),text=True,capture_output=True,timeout=10)
        for bad in [dict(event,status='sent'),dict(event,email_proof=''),dict(event,token_sha256='other')]:
            refused=adapt(bad)
            assert refused.returncode and not refused.stdout and token not in refused.stderr
        cmd=json.loads(adapt(event).stdout)
        assert cmd==json.loads(adapt(event).stdout) and cmd['op']=='outcome'
        return cmd['outcome']
    def outcome(k,event,ok=True):
        return call('closer','crm_actions',dict(op='outcome',key=k,outcome=event),ok=ok)
    event=email_fixture('one')
    outcome('email-timeout',dict(action_id=event['action_id'],dispatch_token=event['dispatch_token'],outcome='unknown'))
    outcome('untrusted-email',event,False)
    trust(True)
    outcome('wrong-email-receipt',dict(event,receipt_ref='fixture:mail:2'),False)
    trust(False)
    outcome('revoked-email',event,False)
    trust(True)
    result=outcome('email-confirmed',event)['value']
    assert outcome('email-confirmed',event)['value']==result
    outcome('email-duplicate',event,False)
    second=email_fixture('two')
    outcome('another-dispatch',dict(second,email_proof=event['email_proof']),False)
    outcome('duplicate-event',second,False)
    outcome('unconfirmed-event',dict(second,email_proof='',receipt_ref='fixture:mail:2'))
    evidence=call('ops','crm_reports',{'kind':'fulfillment'})['delivery_evidence']
    assert evidence['provider_confirmed']==1 and evidence['agent_reported']==2,evidence
    late=email_fixture('three','fixture:mail:3')
    reported=outcome('reported-first',dict(late,email_proof=''))['value']
    verified=outcome('verified-later',late)['value']
    assert verified['attempts'][0]['recorded_at']==reported['attempts'][0]['recorded_at']
    evidence=call('ops','crm_reports',{'kind':'fulfillment'})['delivery_evidence']
    assert evidence['provider_confirmed']==2 and evidence['agent_reported']==2,evidence
    trust(False)
    checks.append('signed email delivery after timeout, revocation, binding, duplicate event and evidence partition')
    asked = call('closer', 'crm_actions', {'op': 'plan', 'key': 'ask-plan', 'plan': {'opportunity_id': deal['id'], 'channel': 'linkedin', 'recipient': 'marina', 'body': 'Always ask check'}})['value']
    assert asked['state'] == 'awaiting_approval', asked
    assert call('closer', 'crm_status', {'section': 'capabilities'})['approval_policy']['mode'] == 'autonomous'
    config['execution'] = {'mode': 'sometimes'}
    config_path.write_text(json.dumps(config))
    bad_mode = subprocess.run([str(ws/'bin/crm'), 'call', '--workspace', str(ws), '--token-file', str(ws/'tokens'/'closer.token'), '--tool', 'crm_status'],
                              input='{}', capture_output=True, text=True, timeout=30)
    assert bad_mode.returncode != 0 and 'execution.mode' in (bad_mode.stdout + bad_mode.stderr), bad_mode
    checks.append('autonomous mode skips approval except always_ask channels; invalid modes are rejected')

    # Rule approvals must describe the policy used at dispatch, not a revoked rule.
    config['execution'] = {'auto_approve': ['email']}
    config_path.write_text(json.dumps(config))
    rule_act = call('closer', 'crm_actions', {'op': 'plan', 'key': 'rule-switch-plan', 'plan': {'opportunity_id': deal['id'], 'channel': 'email', 'recipient': 'rule@example.test', 'body': 'Changed rule fixture'}})['value']
    assert rule_act['approval']['rule_ref'] == 'execution.auto_approve=email'
    config['execution'] = {'mode': 'autonomous'}
    config_path.write_text(json.dumps(config))
    result = call('closer', 'crm_actions', {'op': 'dispatch', 'key': 'rule-switch-dispatch', 'dispatch': {'action_id': rule_act['id'], 'payload_hash': rule_act['payload_hash']}})['value']
    assert result['send_authorized']
    with sqlite3.connect(ws/'crm.db') as db:
        stored = json.loads(db.execute('SELECT payload FROM actions WHERE id=?', (rule_act['id'],)).fetchone()[0])
    assert stored['approval']['rule_ref'] == 'execution.mode=autonomous'
    assert stored['approval']['payload_hash'] == rule_act['payload_hash']
    checks.append('dispatch records the currently applicable rule after policy changes')

    # Legacy opt-in: an agent relays the human's yes from chat with a note.
    config['execution'] = {'allow_chat_approval': True}
    config_path.write_text(json.dumps(config))
    chat_act = call('closer', 'crm_actions', {'op': 'plan', 'key': 'chat-plan', 'plan': {'opportunity_id': deal['id'], 'channel': 'telegram', 'recipient': '@marina', 'body': 'Chat approval check'}})['value']
    assert call('closer', 'crm_actions', {'op': 'approve', 'key': 'chat-no-note', 'approve': {'action_id': chat_act['id'], 'payload_hash': chat_act['payload_hash'], 'decision': 'approve'}}, ok=False)['code'] == 'approval_required'
    call('closer', 'crm_actions', {'op': 'approve', 'key': 'chat-yes', 'approve': {'action_id': chat_act['id'], 'payload_hash': chat_act['payload_hash'], 'decision': 'approve', 'note': 'Human approved in chat'}})
    checks.append('legacy allow_chat_approval still requires a recorded note')

    # Verify strict require_separate_approver mode too.
    config['execution'] = {'require_separate_approver': True, 'allow_chat_approval': True}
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
