#!/usr/bin/env python3
"""Follow-up task closure, identity triage queue and single panel E2E.

Synthetic workspace only: follow-up done/archived guards, triage owner/SLA/
question/dedupe/resolve-without-merge, and the panel aggregate over the real
binary through the CLI.
"""
import json, pathlib, subprocess, sys, tempfile, datetime, socket, time, selectors

binary = str(pathlib.Path(sys.argv[1]).resolve())

with tempfile.TemporaryDirectory(prefix='crm-followup-triage-panel-') as tmp:
    ws = pathlib.Path(tmp) / 'ws'
    subprocess.run([binary, 'setup', '--workspace', str(ws),
                    '--agents', 'finder:lead_gen,closer:sales,ops:crm_manager,left:sales:left:red:own,right:sales:right:blue:own', '--no-worker'],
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

    # A partial replacement cannot turn a follow-up into an ordinary task.
    for state in ('done','canceled'):
        downgraded=dict(archived,state=state)
        for field in ('kind','archived_at','archive_reason'):downgraded.pop(field,None)
        call('closer','crm_tasks',{'op':'save','key':'downgrade-'+state,'task':downgraded},ok=False)
    checks.append('Follow-up kind cannot be removed to bypass evidence/archive rules')

    hidden=call('finder','crm_save_entity',{'key':'hidden','entity':{'kind':'person','name':'Synthetic Sensitive identity'}})['value']
    private_deal=call('right','crm_save_opportunity',{'key':'private-deal','opportunity':{'title':'Private fixture','stage':'lead','currency':'USD'}})['value']
    private_task=call('right','crm_tasks',{'op':'save','key':'private-task','task':{'title':'Private follow-up','kind':'follow_up','state':'open','owner':'right','opportunity_id':private_deal['id']}})['value']
    owned_deal=call('left','crm_save_opportunity',{'key':'handoff-deal','opportunity':{'title':'Handoff fixture','stage':'lead','currency':'USD'}})['value']
    linked_payload={'op':'save','key':'handoff-task','task':{'title':'Linked obligation','kind':'follow_up','state':'open','owner':'left','opportunity_id':owned_deal['id']}}
    linked_task=call('left','crm_tasks',linked_payload)['value']
    assert call('left','crm_tasks',{'op':'list'})['total']==1
    call('ops','crm_save_opportunity',{'key':'handoff-away','opportunity':dict(owned_deal,owner='right')})
    assert call('left','crm_tasks',{'op':'list'})['total']==0
    call('left','crm_tasks',linked_payload,ok=False)
    checks.append('Linked task visibility and cached replay follow current opportunity ownership after handoff')
    own_payload={'op':'save','key':'own-task','task':{'title':'Own follow-up','kind':'follow_up','state':'open','owner':'left','entity_id':hidden['id']}}
    own_task=call('left','crm_tasks',own_payload)['value']
    triage_payload={'op':'triage_add','key':'own-triage','triage':{'ref':'sensitive:1','name':'Synthetic Sensitive identity','owner':'left','candidate_entity_ids':[hidden['id']],'question':'Synthetic Sensitive identity: which profile?'}}
    sensitive=call('left','crm_contacts',triage_payload)['value']
    policy_path=ws/'policy.json';policy=json.loads(policy_path.read_text())
    for principal in policy['principals']:
        if principal['id']=='left':principal['brain']={'deny_ids':[hidden['id']]}
    policy_path.write_text(json.dumps(policy))
    assert call('left','crm_tasks',{'op':'list'})['total']==0
    assert call('left','crm_contacts',{'op':'triage_list'})['total']==0
    panel=call('left','crm_reports',{'kind':'panel'})
    assert panel['follow_ups']['open']==0 and panel['triage']['open']==0
    assert hidden['id'] not in json.dumps(panel)
    for payload in (triage_payload,dict(triage_payload,key='dedupe-hidden'),dict(triage_payload,key='dedupe-trimmed',triage=dict(triage_payload['triage'],ref=' sensitive:1 ',candidate_entity_ids=[]))):
        call('left','crm_contacts',payload,ok=False)
    call('left','crm_tasks',own_payload,ok=False)
    call('left','crm_tasks',{'op':'save','key':'remove-links','task':dict(own_task,entity_id='')},ok=False)
    call('left','crm_tasks',{'op':'save','key':'hidden-deal','task':dict(own_payload['task'],entity_id='',opportunity_id=private_deal['id'])},ok=False)
    call('left','crm_contacts',{'op':'triage_assign','key':'hidden-assign','assign':{'id':sensitive['id'],'expected_version':1,'owner':'left'}},ok=False)
    call('left','crm_contacts',{'op':'triage_resolve','key':'hidden-resolve','resolve':{'id':sensitive['id'],'expected_version':1,'outcome':'dismissed','resolution':'Not visible'}},ok=False)
    events=call('left','crm_events',{'limit':100})
    assert sensitive['id'] not in json.dumps(events) and own_task['id'] not in json.dumps(events)
    # A later ownership change revokes access even to a cached create result.
    move_payload={'op':'triage_add','key':'move','triage':{'ref':'move:1','name':'Synthetic Move','question':'Who owns it?'}}
    moved=call('left','crm_contacts',move_payload)['value']
    call('ops','crm_contacts',{'op':'triage_assign','key':'move-owner','assign':{'id':moved['id'],'expected_version':1,'owner':'right'}})
    call('left','crm_contacts',move_payload,ok=False)
    checks.append('Owner/projection isolation covers list, panel, events, mutation, dedupe and replay after revocation')

    # Exercise the new surface over actual HTTP and stdio MCP too.
    sock=socket.socket();sock.bind(('127.0.0.1',0));port=sock.getsockname()[1];sock.close()
    server=subprocess.Popen([binary,'serve','--workspace',str(ws),'--port',str(port)],stdout=subprocess.DEVNULL,stderr=subprocess.PIPE)
    try:
        deadline=time.monotonic()+10
        while True:
            response=subprocess.run([binary,'call','--remote',f'http://127.0.0.1:{port}','--token-file',str(ws/'tokens/left.token'),'--tool','crm_reports'],input='{"kind":"panel"}',text=True,capture_output=True)
            if response.returncode==0:break
            assert time.monotonic()<deadline;time.sleep(.05)
        panel=json.loads(response.stdout)['data'];assert panel['triage']['open']==0 and panel['follow_ups']['open']==0
        proc=subprocess.Popen([binary,'mcp','--remote',f'http://127.0.0.1:{port}','--token-file',str(ws/'tokens/left.token')],stdin=subprocess.PIPE,stdout=subprocess.PIPE,stderr=subprocess.PIPE,text=True,bufsize=1)
        sel=selectors.DefaultSelector();sel.register(proc.stdout,selectors.EVENT_READ)
        def rpc(i,method,params):
            proc.stdin.write(json.dumps({'jsonrpc':'2.0','id':i,'method':method,'params':params})+'\n');proc.stdin.flush()
            end=time.monotonic()+10
            while time.monotonic()<end:
                assert sel.select(max(0,end-time.monotonic())),'MCP timeout'
                reply=json.loads(proc.stdout.readline())
                if reply.get('id')==i:return reply['result']
            raise AssertionError('MCP timeout')
        try:
            rpc(1,'initialize',{'protocolVersion':'2025-11-25','capabilities':{},'clientInfo':{'name':'triage-e2e','version':'1'}})
            r=rpc(2,'tools/call',{'name':'crm_contacts','arguments':{'op':'triage_list'}})['structuredContent']
            assert r['ok'] and r['data']['total']==0,r
            r=rpc(3,'tools/call',{'name':'crm_contacts','arguments':triage_payload})['structuredContent'];assert not r['ok'],r
        finally:sel.close();proc.terminate();proc.wait(timeout=5)
    finally:server.terminate();server.wait(timeout=5)
    checks.append('HTTP panel and actual stdio MCP preserve triage isolation and replay denial')

    exported=subprocess.run([binary,'subject-export','--workspace',str(ws),'--entity',hidden['id']],capture_output=True,text=True)
    assert exported.returncode==0 and sensitive['id'] in exported.stdout
    erased=subprocess.run([binary,'subject-erase','--workspace',str(ws),'--entity',hidden['id'],'--confirm'],capture_output=True,text=True)
    assert erased.returncode==0,(erased.stdout,erased.stderr)
    assert 'Synthetic Sensitive identity' not in json.dumps(call('ops','crm_contacts',{'op':'triage_list','state':'all'}))
    call('left','crm_contacts',triage_payload,ok=False)
    checks.append('Subject export/erase covers triage and cached creates cannot restore erased identity')

    cfgpath=ws/'config.json';cfg=json.loads(cfgpath.read_text());snapshot=pathlib.Path(tmp)/'tasks.json'
    cfg['tasks']={'mode':'json','path':str(snapshot),'namespace':'external-fixture','max_age_seconds':60};cfgpath.write_text(json.dumps(cfg))
    external={'id':'external-1','revision':'1','owner':'ops','title':'External future','kind':'follow_up','state':'done','completed_at':'2999-01-01T00:00:00Z','evidence_ref':'synthetic-receipt'}
    snapshot.write_text(json.dumps({'generated_at':datetime.datetime.now(datetime.timezone.utc).isoformat(),'tasks':[external]}))
    before=snapshot.read_bytes()
    call('ops','crm_tasks',{'op':'list'},ok=False)
    panel=call('ops','crm_reports',{'kind':'panel'})
    assert panel['follow_ups']=={'status':'unavailable'},panel['follow_ups']
    assert snapshot.read_bytes()==before
    snapshot.write_text(json.dumps({'generated_at':datetime.datetime.now(datetime.timezone.utc).isoformat(),'tasks':[]}))
    assert call('ops','crm_reports',{'kind':'panel'})['follow_ups']['open']==0
    cfg['tasks']={'mode':'disabled'};cfgpath.write_text(json.dumps(cfg))
    assert call('ops','crm_reports',{'kind':'panel'})['follow_ups']=={'status':'unavailable'}
    checks.append('External future closure rejected; unavailable stats omitted, verified empty counts stay zero; source unchanged')

    print(json.dumps({'checks': checks, 'passed': len(checks)}))
