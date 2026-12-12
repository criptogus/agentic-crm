#!/usr/bin/env python3
"""Real binary import, shadow and source identity regressions."""
import datetime,hashlib,json,os,pathlib,selectors,shlex,socket,sqlite3,subprocess,sys,tempfile,time
binary=str(pathlib.Path(sys.argv[1]).resolve());checks=[]
with tempfile.TemporaryDirectory(prefix='crm-adoption-') as tmp:
    root=pathlib.Path(tmp);ws=root/'ws';src=root/'source.csv';planfile=root/'plan.json'
    def run(*args,data=None,ok=True):
        p=subprocess.run([binary,*args],input=json.dumps(data) if data is not None else None,text=True,capture_output=True,timeout=20)
        assert (p.returncode==0)==ok,(p.args,p.stdout,p.stderr)
        return json.loads(p.stdout) if p.stdout.strip() else None
    run('init','--workspace',str(ws))
    cfgpath=ws/'config.json';cfg=json.loads(cfgpath.read_text());cfg['schema']={'pipelines':[{'id':'default','name':'Default','stages':[{'id':'lead','name':'Lead','category':'open'},{'id':'won','name':'Won','category':'won'}]}],'fields':[{'key':'segment','type':'text','label':'Segment'}]};cfgpath.write_text(json.dumps(cfg))
    plan={'source':{'kind':'csv','path':str(src),'id_column':'id'},'pipeline':'default','title_field':'title','stage_field':'stage','stage_map':{'lead':'lead'},'default_currency':'USD','fields':{'segment':'segment'}};planfile.write_text(json.dumps(plan))
    def source(title='A',segment='first'):src.write_text('id,title,stage,segment\n1,'+title+',lead,'+segment+'\n')
    def imp(apply=True):return run('import','--workspace',str(ws),'--plan',str(planfile),*(['--apply'] if apply else []))
    def cli(tool,args):return run('call','--workspace',str(ws),'--tool',tool,data=args)['data']
    def list_full():return cli('crm_list_opportunities',{'output':{'fields':['items']}})
    source();assert imp(False)['create']==1;assert cli('crm_list_opportunities',{})['total']==0;assert imp()['create']==1
    d=list_full()['items'][0];d['amount_minor']=12345
    cli('crm_save_opportunity',{'key':'local-amount','opportunity':d})
    source(segment='second');assert imp()['update']==1
    d=list_full()['items'][0];assert d['fields']['segment']=='second' and d['amount_minor']==12345,d
    source('B','second');assert imp()['update']==1
    source('A','first');assert imp()['update']==1;assert imp()['unchanged']==1
    checks.append('dry run, field updates, unmapped amounts and A-B-A retries')
    other=root/'other.csv';other.write_text(src.read_text());plan['source']['path']=str(other);planfile.write_text(json.dumps(plan));assert imp()['create']==1
    assert cli('crm_list_opportunities',{})['total']==2
    other.write_text('id,title,stage,segment\n')
    sh=run('shadow-report','--workspace',str(ws),'--plan',str(planfile));assert sh['divergent']==1,sh
    run('import','--workspace',str(ws),'--plan',str(planfile),'--apply',ok=False)
    checks.append('source isolation and empty-source divergence')
    note=ws/'brain'/'people'/'invalid.md';note.write_text('---\ntype: person\ntitle: Invalid ID\nid: null\n---\nbody\n');before=note.read_bytes()
    run('assign-ids','--workspace',str(ws),'--apply',ok=False);assert note.read_bytes()==before
    checks.append('invalid existing ID rejected without corrupting source')
    note.unlink()
    def action(op,key,payload,ok=True):
        r=run('call','--workspace',str(ws),'--tool','crm_actions',data={'op':op,'key':key,op:payload},ok=ok)
        if ok:return r['data']['value']
        assert not r['ok'] and r['error']['code']=='approval_required',r
        return r
    def plan_action(key,scheduled=None):
        p={'opportunity_id':d['id'],'channel':'email','recipient':'synthetic@example.test','body':'Synthetic message'}
        if scheduled:p['scheduled_for']=scheduled
        return action('plan',key,p)
    old=plan_action('old-authority-plan')
    action('approve','old-authority-approval',{'action_id':old['id'],'payload_hash':old['payload_hash'],'decision':'approve','note':'Synthetic owner approval'})
    cfg['execution']={'auto_approve':['*'],'external_authorities':['synthetic-authority'],'require_external_authority':True};cfgpath.write_text(json.dumps(cfg))
    action('dispatch','stale-authority-dispatch',{'action_id':old['id'],'payload_hash':old['payload_hash']},ok=False)
    current=plan_action('current-authority-plan');assert current['state']=='awaiting_approval',current
    action('approve','current-authority-approval',{'action_id':current['id'],'payload_hash':current['payload_hash'],'decision':'approve','note':'Synthetic authority approval','authority':'synthetic-authority','authority_ref':'synthetic-reference'})
    cfg['execution']['external_authorities']=['replacement-authority'];cfgpath.write_text(json.dumps(cfg))
    action('dispatch','revoked-authority-dispatch',{'action_id':current['id'],'payload_hash':current['payload_hash']},ok=False)
    cfg['execution']['external_authorities']=['synthetic-authority'];cfgpath.write_text(json.dumps(cfg))
    sent=action('dispatch','valid-authority-dispatch',{'action_id':current['id'],'payload_hash':current['payload_hash']});assert sent['send_authorized'],sent
    action('outcome','authority-receipt',{'action_id':current['id'],'dispatch_token':sent['dispatch_token'],'outcome':'delivered','receipt_ref':'synthetic:authority'})
    checks.append('CLI authority requirement overrides auto-approve and rejects stale/revoked approvals')
    due=(datetime.datetime.now(datetime.timezone.utc)-datetime.timedelta(minutes=1)).isoformat().replace('+00:00','Z')
    queued=plan_action('scheduled-module-action',due)
    recipient=run('backup-keygen','--out',str(root/'synthetic.agekey'))['recipient']
    backup_dir=root/'backups';cfg['backup']={'dir':str(backup_dir),'recipients':[recipient],'interval_hours':1}
    cfg['modules']={m:False for m in ['intelligence','outbound','tasks','backups','reports']};cfgpath.write_text(json.dumps(cfg))
    with sqlite3.connect(ws/'crm.db') as db:before_signals=db.execute('SELECT count(*) FROM signals').fetchone()[0]
    run('work','--workspace',str(ws),'--once')
    with sqlite3.connect(ws/'crm.db') as db:
        assert db.execute('SELECT state FROM actions WHERE id=?',(queued['id'],)).fetchone()[0]=='scheduled'
        assert db.execute('SELECT count(*) FROM signals').fetchone()[0]==before_signals
        assert db.execute('SELECT count(*) FROM backups').fetchone()[0]==0
    assert not backup_dir.exists() or not list(backup_dir.iterdir())
    caps=cli('crm_status',{'section':'capabilities'});disabled={'crm_actions','crm_tasks','crm_signals','crm_insights','crm_backups','crm_reports'}
    assert not disabled.intersection(caps['tools']),caps
    ready=cli('crm_status',{'section':'readiness'});assert ready['intelligence']=='disabled' and ready['analytics']=='disabled' and not ready['tasks_available'],ready
    cfg['modules']['intelligence']=True;cfgpath.write_text(json.dumps(cfg));cli('crm_signals',{'op':'run_cycle'})
    with sqlite3.connect(ws/'crm.db') as db:assert db.execute('SELECT state FROM actions WHERE id=?',(queued['id'],)).fetchone()[0]=='scheduled'
    cfg['modules']['intelligence']=False;cfgpath.write_text(json.dumps(cfg))
    checks.append('CLI worker and run_cycle respect disabled outbound/tasks/intelligence/backups')
    token=root/'reader.token';token.write_text('synthetic-adoption-reader');token.chmod(0o600)
    denied_token=root/'denied.token';denied_token.write_text('synthetic-adoption-denied');denied_token.chmod(0o600)
    principals=[]
    for name,tok,scopes in [('reader',token,{'brain:read':'allow','health:read':'allow'}),('denied',denied_token,{})]:
        principals.append({'id':name,'visibility':'all','token_sha256':hashlib.sha256(tok.read_bytes()).hexdigest(),'scopes':scopes})
    (ws/'policy.json').write_text(json.dumps({'principals':principals}))
    sock=socket.socket();sock.bind(('127.0.0.1',0));port=sock.getsockname()[1];sock.close()
    srv=subprocess.Popen([binary,'serve','--workspace',str(ws),'--port',str(port)],stdout=subprocess.DEVNULL,stderr=subprocess.PIPE)
    try:
        url=f'http://127.0.0.1:{port}';deadline=time.monotonic()+10
        while True:
            p=subprocess.run([binary,'call','--remote',url,'--token-file',str(token),'--tool','crm_status'],input='{"section":"capabilities"}',text=True,capture_output=True,timeout=15)
            if p.returncode==0:break
            assert time.monotonic()<deadline,(p.stdout,p.stderr);time.sleep(.05)
        proc=subprocess.Popen([binary,'mcp','--remote',url,'--token-file',str(token)],cwd=root,stdin=subprocess.PIPE,stdout=subprocess.PIPE,stderr=subprocess.PIPE,text=True,bufsize=1)
        sel=selectors.DefaultSelector();sel.register(proc.stdout,selectors.EVENT_READ)
        def request(i,method,params):
            proc.stdin.write(json.dumps({'jsonrpc':'2.0','id':i,'method':method,'params':params})+'\n');proc.stdin.flush();end=time.monotonic()+10
            while time.monotonic()<end:
                assert sel.select(max(0,end-time.monotonic())),'MCP timeout'
                line=proc.stdout.readline();assert line,'MCP exited';r=json.loads(line)
                if r.get('id')==i:
                    assert 'error' not in r,r
                    return r['result']
            raise AssertionError('MCP timeout')
        try:
            request(1,'initialize',{'protocolVersion':'2025-11-25','capabilities':{},'clientInfo':{'name':'adoption-test','version':'1'}})
            listed={x['name'] for x in request(2,'tools/list',{})['tools']}
            assert listed=={'crm_status','crm_search','crm_get_entity','crm_get_context'} and not disabled.intersection(listed),listed
            remote_caps=request(3,'tools/call',{'name':'crm_status','arguments':{'section':'capabilities'}})['structuredContent']['data']
            assert listed==set(remote_caps['tools']),remote_caps
            checks.append('authenticated remote stdio MCP omits disabled modules and matches scoped capabilities')
        finally:
            sel.close();proc.terminate();proc.wait(timeout=5)
        legacy=root/'legacy.py';marker=root/'legacy-was-called'
        legacy.write_text('import pathlib\npathlib.Path('+repr(str(marker))+').write_text("called")\n')
        shim=pathlib.Path(__file__).resolve().parents[1]/'examples/coexistence/lookup_shim.py'
        env=os.environ.copy();env.update(CRM_BACKEND='agentic',LEGACY_CMD=shlex.join([sys.executable,str(legacy)]),SHIM_LOG=str(root/'shim.jsonl'),SHIM_ALLOW_UNAVAILABLE_FALLBACK='1')
        for tok,expected in [(denied_token,1),(token,0)]:
            env['CRM_CMD']=shlex.join([binary,'call','--remote',url,'--token-file',str(tok)])
            p=subprocess.run([sys.executable,str(shim),'nonexistent-synthetic-name'],env=env,text=True,capture_output=True,timeout=20)
            assert p.returncode==expected and not marker.exists(),(p.returncode,p.stdout,p.stderr)
        rows=[json.loads(line) for line in (root/'shim.jsonl').read_text().splitlines()]
        assert len(rows)==2 and all(r['backend']=='agentic' and r['fallback_reason'] is None for r in rows),rows
        checks.append('coexistence shim never falls back on forbidden or empty even when availability fallback is enabled')
    finally:
        srv.terminate();srv.wait(timeout=5)

assert checks
print(json.dumps({'passed':len(checks),'checks':checks}))
