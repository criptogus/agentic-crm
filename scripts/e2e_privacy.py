#!/usr/bin/env python3
"""Synthetic real-binary privacy regressions, never a production brain."""
import hashlib,json,os,pathlib,selectors,socket,subprocess,sys,tempfile,time
binary=str(pathlib.Path(sys.argv[1]).resolve()); checks=[]
with tempfile.TemporaryDirectory(prefix='crm-privacy-') as tmp:
    ws=pathlib.Path(tmp)/'server'
    def run(*args,data=None):
        return subprocess.run([binary,*args],input=json.dumps(data) if data is not None else None,text=True,capture_output=True,timeout=20)
    assert run('init','--workspace',str(ws)).returncode==0
    cfg=json.loads((ws/'config.json').read_text()); brain=ws/pathlib.Path(cfg['root'])
    def owner(tool,args):
        p=run('call','--workspace',str(ws),'--tool',tool,data=args); assert p.returncode==0,(p.stdout,p.stderr); return json.loads(p.stdout)['data']
    hidden=owner('crm_save_entity',{'key':'hidden','entity':{'kind':'organization','name':'Hidden company'}})['value']
    public=owner('crm_save_entity',{'key':'public','entity':{'kind':'person','name':'Visible person','metadata':{'email':'visible@example.test'}}})['value']
    archived=brain/'people'/'archived.md'
    archived.write_text('---\ntype: person\nid: archived\ntitle: Archived subject\nemail: archived@example.test\nstatus: archived\nconfidentiality: secret\n---\nSynthetic private note\n')
    scopes={s:'allow' for s in ['brain:read','events:read','audit:read','health:read']}
    token=pathlib.Path(tmp)/'agent.token';token.write_text('synthetic-privacy');token.chmod(0o600)
    (ws/'policy.json').write_text(json.dumps({'principals':[{'id':'reader','visibility':'all','token_sha256':hashlib.sha256(token.read_bytes()).hexdigest(),'scopes':scopes,'brain':{'allow_folders':['people'],'fields':['role']}}]}))
    def cli(tool,args):
        p=run('call','--workspace',str(ws),'--token-file',str(token),'--tool',tool,data=args);r=json.loads(p.stdout);assert r['ok'],(r,p.stderr);return r['data']
    assert cli('crm_search',{})['total']==1
    assert hidden['id'] not in json.dumps(cli('crm_events',{}))
    audits=cli('crm_reports',{'kind':'access_audit','audit':{'record_id':public['id']}})['entries']
    assert any(x['tool']=='crm_search' for x in audits),audits
    checks.append('CLI projection, all-visibility event filtering and per-record audit')
    p=run('subject-export','--workspace',str(ws),'--entity','native:archived');r=json.loads(p.stdout)
    assert p.returncode==0 and len(r['entities'])==1,(p.stdout,p.stderr)
    p=run('subject-erase','--workspace',str(ws),'--entity','native:archived');assert p.returncode!=0 and archived.exists()
    p=run('subject-erase','--workspace',str(ws),'--entity','native:archived','--confirm');assert p.returncode==0 and not archived.exists(),(p.stdout,p.stderr)
    checks.append('owner export and confirmed erase include archived blocked notes')
    sock=socket.socket();sock.bind(('127.0.0.1',0));port=sock.getsockname()[1];sock.close()
    srv=subprocess.Popen([binary,'serve','--workspace',str(ws),'--port',str(port)],stdout=subprocess.DEVNULL,stderr=subprocess.PIPE)
    try:
        url=f'http://127.0.0.1:{port}';deadline=time.monotonic()+10
        while True:
            p=run('call','--remote',url,'--token-file',str(token),'--tool','crm_search',data={})
            if p.returncode==0:break
            assert time.monotonic()<deadline,(p.stdout,p.stderr);time.sleep(.05)
        assert json.loads(p.stdout)['data']['total']==1
        checks.append('authenticated remote HTTP CLI preserves projection')
        proc=subprocess.Popen([binary,'mcp','--remote',url,'--token-file',str(token)],cwd=tmp,stdin=subprocess.PIPE,stdout=subprocess.PIPE,stderr=subprocess.PIPE,text=True,bufsize=1)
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
            initialized=request(1,'initialize',{'protocolVersion':'2025-11-25','capabilities':{},'clientInfo':{'name':'privacy-test','version':'1'}})
            assert initialized['serverInfo']['version']!='0.18.0-alpha',initialized
            if os.environ.get('CRM_EXPECTED_RELEASE_VERSION'): assert initialized['serverInfo']['version']==os.environ['CRM_EXPECTED_RELEASE_VERSION'],initialized
            r=request(2,'tools/call',{'name':'crm_get_entity','arguments':{'id':hidden['id']}})['structuredContent']
            assert not r['ok'] and r['error']['code']=='not_found',r
            r=request(3,'tools/call',{'name':'crm_search','arguments':{}})['structuredContent']
            assert r['ok'] and r['data']['total']==1 and 'visible@example.test' not in json.dumps(r),r
            checks.append('remote stdio MCP hidden-entity denial and field projection')
        finally:
            sel.close();proc.terminate();proc.wait(timeout=5)
    finally:
        srv.terminate();srv.wait(timeout=5)
assert checks
print(json.dumps({'passed':len(checks),'checks':checks}))
