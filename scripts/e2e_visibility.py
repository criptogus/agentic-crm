#!/usr/bin/env python3
"""Real-binary people/teams authorization journeys; isolated synthetic fixtures only."""
import hashlib, json, os, pathlib, selectors, socket, sqlite3, subprocess, sys, tempfile, time
import urllib.error, urllib.request

binary = str(pathlib.Path(sys.argv[1]).resolve())
repo = pathlib.Path(__file__).resolve().parents[1]
checks = []
with tempfile.TemporaryDirectory(prefix='crm-visibility-e2e-') as tmp:
    ws = pathlib.Path(tmp)/'workspace'
    subprocess.run([binary,'init','--workspace',str(ws)],check=True,capture_output=True)
    specs = [('ana','Ana','south','team'),('ana_own','Ana','south','own'),
             ('bia','Bia','south','team'),('caio','Caio','north','team'),('boss','Boss','','all')]
    tokens = {a:'synthetic-visibility-'+a for a,_,_,_ in specs}
    policy = {'principals':[{'id':a,'role':'sales','person':p,'team':t,'visibility':v,
              'token_sha256':hashlib.sha256(tokens[a].encode()).hexdigest(),'scopes':{}}
              for a,p,t,v in specs]}
    pp = ws/'policy.json'
    def write_policy(): pp.write_text(json.dumps(policy))
    write_policy()
    def env(actor): return dict(os.environ,CRM_AGENT_TOKEN=tokens[actor])
    def cli(tool,args,actor='ana',error=None):
        p=subprocess.run([binary,'call','--workspace',str(ws),'--tool',tool],input=json.dumps(args),
                         text=True,capture_output=True,env=env(actor),timeout=20)
        r=json.loads(p.stdout)
        assert r['ok']==(error is None),(tool,r,p.stderr)
        assert (p.returncode==0)==(error is None),(tool,p.returncode)
        if error:
            assert r['error']['code']==error,r
            return r['error']
        return r['data']
    def command(key,operation,field,payload,actor='ana',error=None):
        return cli('crm_execute_command',{'key':key,'operation':operation,field:payload},actor,error)
    def save(key,payload,actor='ana'): return command(key,'save_opportunity','opportunity',payload,actor)['value']
    south=save('south',{'title':'Synthetic south','stage':'lead','currency':'USD'})
    bia=save('bia',{'title':'Synthetic Bia','stage':'lead','currency':'USD'},'bia')
    north=save('north',{'title':'Synthetic north','stage':'proposal','currency':'USD'},'caio')
    for actor,count in [('ana',2),('ana_own',1),('caio',1),('boss',3)]:
        assert cli('crm_list_opportunities',{},actor)['total']==count
    history=cli('crm_pipeline_history',{})['stages']
    assert {x['stage'] for x in history}=={'lead'},history
    assert sum(x['entered'] for x in history)==2,history
    checks.append('CLI team/person/own visibility and filtered pipeline history')
    src=command('source','record_source','source',{'kind':'meeting','external_ref':'synthetic-private',
        'occurred_at':'2026-12-01T10:00:00Z','text':'Synthetic confidential transcript.','visibility':'private'})['value']
    assert cli('crm_get_source',{'id':src['id']},'ana_own')['source']['text']=='Synthetic confidential transcript.'
    cli('crm_get_source',{'id':src['id']},'bia','not_found')
    assert cli('crm_list_sources',{},'bia')['total']==0
    checks.append('CLI private transcript allowed for same person and denied to teammate')
    command('monitor','monitor','monitor',{'max_signals':100},'boss')
    signals=cli('crm_list_signals',{})['items']
    sig=next(s for s in signals if s['opportunity_id']==south['id'] and s['state']=='open')
    handoff=dict(south,owner='caio')
    moved=save('handoff',handoff)
    replay=command('handoff','save_opportunity','opportunity',handoff)
    assert replay['replayed'] and replay['value']==moved,replay
    command('hidden-ack','ack_signal','ack',{'id':sig['id']},error='not_found')
    cli('crm_get_brief',{'id':south['id']},error='not_found')
    policy['principals'][0]['scopes']['opportunities:write']='deny';write_policy()
    command('handoff','save_opportunity','opportunity',handoff,error='forbidden')
    policy['principals'][0]['scopes'].clear();write_policy()
    checks.append('CLI cross-team handoff, hidden signal denial and replay with current permissions')
    for scope in ['analytics:read','opportunities:read','actions:read']:
        policy['principals'][0]['scopes'][scope]='deny';write_policy()
        cli('crm_scoreboard',{},error='forbidden')
        policy['principals'][0]['scopes'].clear()
    write_policy()
    assert cli('crm_scoreboard',{})['rows']
    checks.append('CLI scoreboard requires analytics, opportunity and action read scopes')

    mcp=subprocess.Popen([binary,'mcp','--workspace',str(ws)],stdin=subprocess.PIPE,stdout=subprocess.PIPE,
                         stderr=subprocess.PIPE,text=True,bufsize=1,env=env('bia'))
    sel=selectors.DefaultSelector();sel.register(mcp.stdout,selectors.EVENT_READ)
    def request(i,method,params):
        mcp.stdin.write(json.dumps({'jsonrpc':'2.0','id':i,'method':method,'params':params})+'\n');mcp.stdin.flush()
        deadline=time.monotonic()+15
        while time.monotonic()<deadline:
            assert sel.select(max(0,deadline-time.monotonic())),'MCP timeout'
            line=mcp.stdout.readline();assert line,'MCP exited'
            r=json.loads(line)
            if r.get('id')==i:
                assert 'error' not in r,r
                return r['result']
        raise AssertionError('MCP timeout')
    try:
        request(1,'initialize',{'protocolVersion':'2025-11-25','capabilities':{},'clientInfo':{'name':'visibility-e2e','version':'1'}})
        mcp.stdin.write('{"jsonrpc":"2.0","method":"notifications/initialized"}\n');mcp.stdin.flush()
        r=request(2,'tools/call',{'name':'crm_list_opportunities','arguments':{}})['structuredContent']
        assert r['ok'] and r['data']['total']==1,r
        r=request(3,'tools/call',{'name':'crm_get_source','arguments':{'id':src['id']}})['structuredContent']
        assert not r['ok'] and r['error']['code']=='not_found',r
        r=request(4,'tools/call',{'name':'crm_get_brief','arguments':{'id':south['id']}})['structuredContent']
        assert not r['ok'] and r['error']['code']=='not_found',r
        checks.append('stdio MCP filtered list, private source and hidden opportunity contracts')
    finally:
        sel.close();mcp.stdin.close()
        try:mcp.wait(timeout=5)
        except subprocess.TimeoutExpired:mcp.kill();mcp.wait(timeout=5)

    sock=socket.socket();sock.bind(('127.0.0.1',0));port=sock.getsockname()[1];sock.close()
    server=subprocess.Popen([binary,'serve','--workspace',str(ws),'--port',str(port)],stdout=subprocess.DEVNULL,stderr=subprocess.PIPE)
    def http_call(actor,tool,args):
        req=urllib.request.Request(f'http://127.0.0.1:{port}/api/tools/{tool}',json.dumps(args).encode(),
            {'Authorization':'Bearer '+tokens[actor],'Content-Type':'application/json'})
        try:
            with urllib.request.urlopen(req,timeout=2) as response:return response.status,json.load(response)
        except urllib.error.HTTPError as e:return e.code,json.load(e)
    try:
        deadline=time.monotonic()+10
        while True:
            try:status,r=http_call('ana','crm_list_opportunities',{});break
            except urllib.error.URLError:
                assert time.monotonic()<deadline,'HTTP startup timeout';time.sleep(.05)
        assert status==200 and r['data']['total']==1,(status,r)
        status,r=http_call('bia','crm_get_source',{'id':src['id']})
        assert not r['ok'] and r['error']['code']=='not_found',(status,r)
        status,r=http_call('ana','crm_execute_command',{'key':'http-hidden-ack','operation':'ack_signal','ack':{'id':sig['id']}})
        assert not r['ok'] and r['error']['code']=='not_found',(status,r)
        checks.append('HTTP filtered opportunities, private transcript and hidden signal denial')
    finally:
        server.terminate();server.wait(timeout=5)

    # Deliberately corrupt only this disposable fixture after all normal journeys.
    with sqlite3.connect(ws/'crm.db') as db:
        db.execute('UPDATE deals SET payload=? WHERE id=?',('{invalid-json',north['id']))
    cli('crm_list_signals',{},error='operation_failed')
    checks.append('CLI corrupt opportunity storage fails closed for signal visibility')

    bootstrap=pathlib.Path(tmp)/'bootstrap'
    p=subprocess.run([sys.executable,str(repo/'scripts/bootstrap.py'),'--workspace',str(bootstrap),
        '--binary',binary,'--no-worker','--agents','ana:sales:Ana:south,ana_own:sales:Ana:south:own'],
        text=True,capture_output=True,timeout=30)
    assert p.returncode==0,p.stderr
    for actor,visibility in [('ana','team'),('ana_own','own')]:
        token=(bootstrap/'tokens'/f'{actor}.token').read_text().strip()
        p=subprocess.run([str(bootstrap/'bin/crm'),'call','--workspace',str(bootstrap),'--tool','crm_whoami'],
            input='{}',text=True,capture_output=True,env=dict(os.environ,CRM_AGENT_TOKEN=token),timeout=20)
        r=json.loads(p.stdout);assert p.returncode==0 and r['ok'],r
        assert (r['data']['person'],r['data']['team'],r['data']['visibility'])==('Ana','south',visibility),r
    p=subprocess.run([sys.executable,str(repo/'scripts/launch.py'),'--workspace',str(bootstrap),'call','--tool','crm_wait_events'],input='{}',text=True,capture_output=True,timeout=20)
    r=json.loads(p.stdout);assert p.returncode==0 and r['ok'],r
    checks.append('bootstrap-generated tokens preserve person, team and explicit/default visibility')
assert checks
print(json.dumps({'passed':len(checks),'checks':checks,'environment':'isolated synthetic fixtures; no live deployment validation'}))
