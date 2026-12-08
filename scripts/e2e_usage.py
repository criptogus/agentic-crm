#!/usr/bin/env python3
"""Real CLI/HTTP/MCP usage recording, isolation and failure tests; synthetic only."""
import concurrent.futures, datetime, json, pathlib, selectors, socket, sqlite3, subprocess, sys, tempfile, time
binary = str(pathlib.Path(sys.argv[1]).resolve())
checks = []
with tempfile.TemporaryDirectory(prefix='crm-usage-') as tmp:
    ws = pathlib.Path(tmp)/'crm'
    subprocess.run([binary,'setup','--workspace',str(ws),'--agents','seller:sales,other:sales,ops:crm_manager','--no-worker'],check=True,capture_output=True,timeout=120)
    def call(who, tool, args, ok=True, remote=None):
        base=['--remote',remote] if remote else ['--workspace',str(ws)]
        p=subprocess.run([binary,'call',*base,'--token-file',str(ws/'tokens'/f'{who}.token'),'--tool',tool],input=json.dumps(args),text=True,capture_output=True,timeout=30)
        r=json.loads(p.stdout);assert r['ok']==ok,(p.stdout,p.stderr)
        return r['data'] if ok else r['error']
    def usage(who='seller',all=False,remote=None):
        return call(who,'crm_status',{'section':'usage','usage_all':all},remote=remote)
    initial=usage();assert initial['calls']==0 and initial['rows']==[],initial
    secret='PRIVATE-SYNTHETIC-PAYLOAD@example.test'
    call('seller','crm_search',{'query':secret})
    call('other','crm_search',{'query':'other'})
    before=usage();assert before['calls']==1 and len(before['rows'])==1,before
    assert before['rows'][0]['agent']=='self'
    assert usage()['calls']==1 # export does not count itself
    assert call('seller','crm_status',{'section':'usage','usage_all':True},False)['code']=='forbidden'
    # Invalid output controls must be counted, unlike legacy read audit.
    call('seller','crm_search',{'output':{'max_bytes':1}},False)
    call('seller',secret,{},False)
    call('seller','crm_tasks',{'op':secret},False)
    r=usage();assert r['calls']==4 and r['failed_calls']==3,r
    assert any(x['tool']=='unknown' for x in r['rows'])
    assert any(x['operation']=='other' for x in r['rows'])
    assert secret not in json.dumps(r)
    checks.append('CLI: success/failure counts, export exclusion, caller isolation and allowlisted labels')
    with concurrent.futures.ThreadPoolExecutor(max_workers=4) as pool:
        list(pool.map(lambda _:call('seller','crm_search',{}),range(8)))
    r=usage();assert r['calls']==12,r
    assert all(x['mean_ms']>=0 and x['max_ms']>=x['mean_ms'] for x in r['rows'])
    cfgpath=ws/'config.json';cfg=json.loads(cfgpath.read_text());cfg.setdefault('modules',{})['learning']=False;cfgpath.write_text(json.dumps(cfg))
    r=usage();assert next(x for x in r['adoption'] if x['tool']=='crm_learning')['observation']=='disabled'
    assert next(x for x in r['adoption'] if x['tool']=='crm_search')['observation']=='success_observed'
    checks.append('concurrent process increments persist; adoption separates disabled and observed')
    # Real worker cycles have their own series, not fabricated tool calls.
    subprocess.run([binary,'work','--workspace',str(ws),'--token-file',str(ws/'tokens'/'worker.token'),'--once'],check=True,capture_output=True,timeout=30)
    r=usage('ops',True);assert any(x['tool']=='worker_cycle' and x['calls']==1 for x in r['rows']),r
    assert len({x['agent'] for x in r['rows']})>=3
    assert all('actor' not in x for x in r['rows'])
    assert all(x['agent'].startswith('agent-') for x in r['rows'])
    checks.append('real worker cycle and audit-scoped workspace aliases')
    sock=socket.socket();sock.bind(('127.0.0.1',0));port=sock.getsockname()[1];sock.close()
    url=f'http://127.0.0.1:{port}'
    srv=subprocess.Popen([binary,'serve','--workspace',str(ws),'--port',str(port)],stdout=subprocess.DEVNULL,stderr=subprocess.PIPE)
    try:
        deadline=time.monotonic()+10
        while True:
            try:
                with socket.create_connection(('127.0.0.1',port),timeout=.2):break
            except OSError:
                assert time.monotonic()<deadline,'HTTP startup timeout';time.sleep(.05)
        prior=usage()['calls']
        call('seller','crm_search',{},remote=url)
        assert usage(remote=url)['calls']==prior+1
        assert call('seller','crm_status',{'section':'usage','usage_all':True},False,remote=url)['code']=='forbidden'
        proc=subprocess.Popen([binary,'mcp','--remote',url,'--token-file',str(ws/'tokens'/'seller.token')],stdin=subprocess.PIPE,stdout=subprocess.PIPE,stderr=subprocess.PIPE,text=True,bufsize=1)
        sel=selectors.DefaultSelector();sel.register(proc.stdout,selectors.EVENT_READ)
        def req(i,method,params):
            proc.stdin.write(json.dumps({'jsonrpc':'2.0','id':i,'method':method,'params':params})+'\n');proc.stdin.flush()
            deadline=time.monotonic()+15
            while time.monotonic()<deadline:
                assert sel.select(max(0,deadline-time.monotonic())),'MCP timeout'
                line=proc.stdout.readline();assert line,'MCP exited';r=json.loads(line)
                if r.get('id')==i:
                    assert 'error' not in r,r
                    return r['result']
            raise AssertionError('MCP timeout')
        try:
            req(1,'initialize',{'protocolVersion':'2025-11-25','capabilities':{},'clientInfo':{'name':'usage-fixture','version':'1'}})
            result=req(2,'tools/call',{'name':'crm_status','arguments':{'section':'usage'}})
            assert not result.get('isError'),result
            def successful_searches():
                return sum(row['calls'] for row in usage()['rows']
                           if row['tool']=='crm_search' and row['outcome']=='ok')
            before_search=successful_searches()
            result=req(3,'tools/call',{'name':'crm_search','arguments':{'query':'synthetic'}})
            assert not result.get('isError') and result['structuredContent']['ok'],result
            assert successful_searches()==before_search+1
        finally:
            sel.close();proc.terminate();proc.wait(timeout=5)
        checks.append('authenticated HTTP and actual remote stdio MCP report and record usage')
    finally:
        srv.terminate();srv.wait(timeout=5)
    exporter=pathlib.Path(__file__).with_name('export_usage.py')
    export=pathlib.Path(tmp)/'usage.json'
    command=[sys.executable,str(exporter),'--binary',binary,'--workspace',str(ws),'--token-file',str(ws/'tokens'/'ops.token'),'--all','--output',str(export)]
    p=subprocess.run(command,text=True,capture_output=True,timeout=30)
    assert p.returncode==0,(p.stdout,p.stderr)
    saved=json.loads(export.read_text());assert saved['calls']>0 and secret not in export.read_text()
    assert export.stat().st_mode & 0o777 == 0o600
    assert subprocess.run(command,capture_output=True,timeout=30).returncode==1
    # Exercise malformed binary responses through the real exporter subprocess.
    fake=pathlib.Path(tmp)/'fake-crm'
    malformed=[None,[],{'ok':True,'data':dict(saved,calls=-1)},
               {'ok':True,'data':dict(saved,calls=saved['calls']+1)},
               {'ok':True,'data':dict(saved,failed_calls=True)}]
    for index,response in enumerate(malformed):
        fake.write_text('#!'+sys.executable+'\nprint('+repr(json.dumps(response))+')\n');fake.chmod(0o700)
        bad_output=pathlib.Path(tmp)/('bad-'+str(index)+'.json')
        bad=command.copy();bad[bad.index('--binary')+1]=str(fake);bad[-1]=str(bad_output)
        p=subprocess.run(bad,text=True,capture_output=True,timeout=30)
        assert p.returncode==1 and not bad_output.exists() and 'Traceback' not in p.stderr,(p.stdout,p.stderr)
    empty=dict(saved,rows=[],calls=0,failed_calls=0)
    for index,report in enumerate([empty,dict(saved,truncated=True)]):
        fake.write_text('#!'+sys.executable+'\nprint('+repr(json.dumps({'ok':True,'data':report}))+')\n')
        partial=command.copy();partial[partial.index('--binary')+1]=str(fake);partial[-1]=str(pathlib.Path(tmp)/('partial-'+str(index)+'.json'))
        p=subprocess.run(partial,text=True,capture_output=True,timeout=30)
        assert p.returncode==2,(p.stdout,p.stderr)
    checks.append('one-command private sanitized export and overwrite rejection, malformed evidence and partial exit codes')
    # Old buckets are removed and never attributed to current adoption.
    with sqlite3.connect(ws/'crm.db') as db:
        db.execute("INSERT INTO tool_usage VALUES(0,'seller','crm_search','default','ok',999,1,1,'1970-01-01T00:00:00Z')")
    call('seller','crm_search',{})
    with sqlite3.connect(ws/'crm.db') as db:
        assert db.execute('SELECT count(*) FROM tool_usage WHERE hour=0').fetchone()[0]==0
        dump=json.dumps(db.execute('SELECT * FROM tool_usage').fetchall());assert secret not in dump
        db.execute('DROP TABLE tool_usage')
    call('seller','crm_search',{}) # optional telemetry must not turn a read/write into an ambiguous failure
    assert call('seller','crm_status',{'section':'usage'},True)['calls']==1 # new CLI migration recreates missing auxiliary table
    checks.append('retention, payload exclusion and additive metadata migration')
assert checks
print(json.dumps({'passed':len(checks),'checks':checks}))
