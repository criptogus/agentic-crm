#!/usr/bin/env python3
"""Multi-agent follow-through E2E through the real binary and per-agent tokens.

The CRM has no connectors. This script plays the host: it "ingests" a synthetic
meeting, extracts commitments with exact quotes, plans a message, relays an owner
approval through the separate approver identity, pretends to send through its own
connector and reports the receipt. Nothing leaves the machine."""
import json, pathlib, subprocess, sys, tempfile, sqlite3

binary = sys.argv[1]
repo = pathlib.Path(__file__).resolve().parents[1]
with tempfile.TemporaryDirectory(prefix='crm-followthrough-') as tmp:
    ws = pathlib.Path(tmp) / 'ws'
    subprocess.run([sys.executable, str(repo/'scripts/bootstrap.py'), '--workspace', str(ws), '--binary', binary,
                    '--agents', 'sdr:sdr,closer:sales,ops:crm_manager,sales.eu:sales', '--no-worker'], check=True, capture_output=True, timeout=120)

    def call(agent, tool, args, ok=True):
        p = subprocess.run([sys.executable, str(repo/'scripts/launch.py'), '--workspace', str(ws), '--agent', agent, 'call', '--tool', tool],
                           input=json.dumps(args), capture_output=True, text=True, timeout=30)
        r = json.loads(p.stdout)
        assert r['ok'] == ok, (agent, tool, r)
        return r.get('data') if ok else r['error']

    def cmd(agent, key, op, field, payload, ok=True):
        d = call(agent, 'crm_execute_command', {'key': key, 'operation': op, field: payload}, ok)
        return d['value'] if ok else d

    checks=[]
    assert call('sales.eu','crm_whoami',{})['actor']=='sales.eu'
    checks.append('safe dotted agent ID bootstraps and launches')
    deal = cmd('sdr', 'lead', 'save_opportunity', 'opportunity', {'title': 'Acme annual kickoff keynote', 'stage': 'lead', 'currency': 'BRL', 'amount_minor': 4500000})
    assert deal['owner'] == 'sdr'
    deal['stage'], deal['owner'] = 'qualified', 'closer'
    handoff = dict(deal)
    deal = cmd('sdr', 'handoff', 'save_opportunity', 'opportunity', deal)
    before=len(call('ops','crm_list_events',{'limit':100}))
    assert cmd('sdr','handoff','save_opportunity','opportunity',handoff)==deal
    assert len(call('ops','crm_list_events',{'limit':100}))==before
    assert cmd('sdr','fresh-handoff','save_opportunity','opportunity',handoff,ok=False)['code']=='forbidden'
    checks.append('handoff replay across processes preserves result without duplicate event')
    policy_path=ws/'policy.json';policy=json.loads(policy_path.read_text())
    for principal in policy['principals']:
        if principal['id']=='sdr':principal['scopes']['opportunities:write']='deny'
    policy_path.write_text(json.dumps(policy))
    assert cmd('sdr','handoff','save_opportunity','opportunity',handoff,ok=False)['code']=='forbidden'
    for principal in policy['principals']:
        if principal['id']=='sdr':principal['scopes'].pop('opportunities:write')
    policy_path.write_text(json.dumps(policy))
    checks.append('revoked tool scope still blocks historical handoff replay')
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
    replay=cmd('closer','go','begin_dispatch','dispatch',{'action_id':act['id'],'payload_hash':act['payload_hash']})
    assert disp['send_authorized'] and not replay['send_authorized'] and replay['dispatch_token']==disp['dispatch_token']
    assert cmd('ops', 'go-again', 'begin_dispatch', 'dispatch', {'action_id': act['id'], 'payload_hash': act['payload_hash']}, ok=False)['code'] == 'forbidden'
    assert cmd('closer', 'go-again', 'begin_dispatch', 'dispatch', {'action_id': act['id'], 'payload_hash': act['payload_hash']}, ok=False)['code'] == 'already_dispatched'
    cmd('closer','uncertain','record_outcome','outcome',{'action_id':act['id'],'dispatch_token':disp['dispatch_token'],'outcome':'unknown'})
    replay=cmd('closer','go','begin_dispatch','dispatch',{'action_id':act['id'],'payload_hash':act['payload_hash']})
    assert not replay['send_authorized'] and replay['action']['state']=='unknown'
    # Expire the grant in this isolated fixture; reconciliation must remain possible.
    with sqlite3.connect(ws/'crm.db') as db:
        db.execute("UPDATE actions SET payload=json_set(payload,'$.approval_expires_at','2000-01-01T00:00:00Z') WHERE id=?",(act['id'],))
    cmd('closer', 'out', 'record_outcome', 'outcome', {'action_id': act['id'], 'dispatch_token': disp['dispatch_token'], 'outcome': 'delivered', 'receipt_ref': 'host-connector:msg-42'})

    report = call('ops', 'crm_fulfillment', {})
    assert report['commitments'] == {'fulfilled_on_time': 1, 'open': 1}, report
    assert report['on_time_rate'] == 1 and report['actions'] == {'delivered': 1}, report
    assert call('ops', 'crm_list_commitments', {'state': 'open'})['total'] == 1
    replay=cmd('closer','go','begin_dispatch','dispatch',{'action_id':act['id'],'payload_hash':act['payload_hash']})
    assert not replay['send_authorized'] and replay['action']['state']=='delivered'
    checks.append('dispatch replay never authorizes another send; expired unknown reconciles')
    for retry in (False,True):
        prefix='retry' if retry else 'first'
        planned=cmd('closer',prefix+'-plan','plan_action','action',{'opportunity_id':deal['id'],'channel':'email','recipient':'robot@example.test','body':'Expiry fixture'})
        cmd('approver',prefix+'-grant','grant_approval','grant',{'action_id':planned['id'],'payload_hash':planned['payload_hash'],'decision':'approve'})
        dispatch_args={'action_id':planned['id'],'payload_hash':planned['payload_hash']}
        if retry:
            attempt=cmd('closer',prefix+'-attempt','begin_dispatch','dispatch',dispatch_args)
            cmd('closer',prefix+'-failed','record_outcome','outcome',{'action_id':planned['id'],'dispatch_token':attempt['dispatch_token'],'outcome':'failed'})
        with sqlite3.connect(ws/'crm.db') as db:
            db.execute("UPDATE actions SET payload=json_set(payload,'$.approval_expires_at','2000-01-01T00:00:00Z') WHERE id=?",(planned['id'],))
        assert cmd('closer',prefix+'-expired','begin_dispatch','dispatch',dispatch_args,ok=False)['code']=='approval_required'
    checks.append('expired approved actions reject initial dispatch and failed retries')
    config_path=ws/'config.json';config=json.loads(config_path.read_text());config['execution']={'auto_approve':['call']};config_path.write_text(json.dumps(config))
    planned=cmd('closer','auto-plan','plan_action','action',{'opportunity_id':deal['id'],'channel':'call','recipient':'robot@example.test','body':'Auto fixture'})
    config['execution']['auto_approve']=[];config_path.write_text(json.dumps(config))
    assert cmd('closer','auto-revoked','begin_dispatch','dispatch',{'action_id':planned['id'],'payload_hash':planned['payload_hash']},ok=False)['code']=='approval_required'
    checks.append('current operator configuration revokes automatic channel authority')
    task=cmd('ops','task','save_task','task',{'title':'Manager job','owner':'ops','state':'open'})
    scheduled=cmd('ops','job','schedule_job','schedule',{'task':{'provider':'native-tasks','id':task['id'],'revision':task['revision']},'due':'2020-01-01T00:00:00Z','max_attempts':2,'draft':{'deal_id':deal['id'],'recipient':'robot@example.test','body':'Manager draft'}})
    lease=cmd('ops','claim','claim_job','claim',{'lease_seconds':30})['job']
    assert lease['id']==scheduled['id']
    finished=cmd('ops','finish','finish_job','finish',{'id':lease['id'],'token':lease['lease_token']})
    assert finished['state']=='succeeded'
    checks.append('manager role completes the entire scheduled draft lifecycle')
    for index,agent_id in enumerate(['../escape','/absolute','bad/name','bad\\name','a'*65]):
        target=pathlib.Path(tmp)/('rejected-'+str(index))
        rejected=subprocess.run([sys.executable,str(repo/'scripts/bootstrap.py'),'--workspace',str(target),'--binary',binary,'--agents',agent_id+':sdr','--no-worker'],capture_output=True,text=True,timeout=30)
        assert rejected.returncode!=0 and not target.exists(),agent_id
        rejected=subprocess.run([sys.executable,str(repo/'scripts/launch.py'),'--workspace',str(ws),'--agent',agent_id,'call','--tool','crm_whoami'],capture_output=True,text=True,timeout=30)
        assert rejected.returncode!=0 and 'Invalid agent ID' in rejected.stderr
    checks.append('unsafe agent paths rejected before creating files or reading tokens')
    assert checks
    print(json.dumps({'passed':len(checks),'checks':checks,'on_time_rate':report['on_time_rate'],'delivery':'synthetic host receipt; no message sent'}))
