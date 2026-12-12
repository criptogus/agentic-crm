#!/usr/bin/env python3
"""Complete profile: synthetic CLI/MCP/HTTP, external authority and native fallback."""
import datetime, hashlib, json, pathlib, re, selectors, socket, subprocess, sys, tempfile, time, urllib.error, urllib.request

binary = str(pathlib.Path(sys.argv[1]).resolve())
checks = []

def run(args, payload=None, success=True):
    p = subprocess.run([binary, *args], input=json.dumps(payload) if payload is not None else None,
                       text=True, capture_output=True, timeout=30)
    assert (p.returncode == 0) == success, (args, p.stdout, p.stderr)
    return json.loads(p.stdout) if p.stdout.strip() else None

def ok(r):
    assert r['ok'], r
    return r['data']

with tempfile.TemporaryDirectory(prefix='crm-agent-profile-') as tmp:
    root = pathlib.Path(tmp)
    for profile in ['typo', '']:
        invalid = root / 'invalid'
        run(['setup', '--workspace', str(invalid), '--profile', profile, '--no-worker'], success=False)
        assert not invalid.exists()
    checks.append('unknown profiles rejected before creating workspace')

    def setup(ws, *args):
        return run(['setup', '--workspace', str(ws), '--profile', 'agent-full', '--no-worker', *args])
    def doctor(ws, success=True):
        return run(['doctor', '--workspace', str(ws), '--require-profile', 'agent-full'], success=success)
    def cli(ws, tool, args):
        return run(['call', '--workspace', str(ws), '--token-file', str(ws/'grokbot.token'), '--tool', tool], args)

    native = root/'native'
    report = setup(native)
    assert report['profile']=='agent-full' and not report['profile_readiness']['configuration_ready']
    assert 'brain_empty' in doctor(native, False)['profile_readiness']['blockers']
    ok(cli(native,'crm_save_entity',{'key':'first','entity':{'kind':'person','name':'Synthetic Native','metadata':{'email':'native@example.test'}}}))
    assert doctor(native)['profile_readiness']['configuration_ready']
    assert report['execution_mode']=='approval' and not (native/'tokens/owner.mcp.json').exists()
    checks.append('native provisioning remains unready until a real entity exists; owner key is separate')

    brain=root/'external'; (brain/'People').mkdir(parents=True); (brain/'Companies').mkdir()
    (brain/'People/person.md').write_text('---\ntitle: Synthetic Person\nemail: fixture@example.test\n---\nSynthetic fixture\n')
    (brain/'Companies/company.md').write_text('---\nid: company-1\ntitle: Synthetic Company\n---\n')
    snapshot=root/'tasks.json'
    def fresh():
        snapshot.write_text(json.dumps({'generated_at':datetime.datetime.now(datetime.timezone.utc).isoformat(),
            'tasks':[{'id':'source-1','revision':'v1','title':'Synthetic canonical task','owner':'source','state':'open'}]}))
    fresh()
    cfg=root/'brain.json'
    cfg.write_text(json.dumps({'mode':'markdown','root':'external','namespace':'existing',
        'mappings':[{'folder':'People','kind':'person','name_field':'title','id_field':'id','identity_fields':['email']},
                    {'folder':'Companies','kind':'organization','name_field':'title','id_field':'id'}],
        'tasks':{'mode':'json','path':'tasks.json','namespace':'canonical','max_age_seconds':300},
        'modules':{'marketing':False}, 'automation':{'daily_runs':7}, 'custom_extension':{'preserve':True}}))
    before={str(p):hashlib.sha256(p.read_bytes()).hexdigest() for p in [cfg,snapshot,*brain.rglob('*.md')]}
    ws=root/'connected'; report=setup(ws,'--brain-config',str(cfg))
    assert report['profile_readiness']['configuration_ready'] and report['profile_readiness']['runtime_validation']=='pending_host_acceptance'
    actual=json.loads((ws/'config.json').read_text())
    assert all(actual['modules'].values()) and len(actual['modules'])==8
    assert actual['automation']['daily_runs']==7 and actual['custom_extension']=={'preserve':True}
    assert actual['tasks']['namespace']=='canonical' and pathlib.Path(actual['tasks']['path'])==snapshot
    assert not report['profile_readiness']['backup_configured'] and not report['profile_readiness']['wake_configured']
    assert doctor(ws)['profile_readiness']['configuration_ready']
    run(['setup','--workspace',str(root/'bad-tasks'),'--profile','agent-full','--brain-config',str(cfg),'--native-tasks','--no-worker'],success=False)
    assert not (root/'bad-tasks').exists()
    checks.append('external profile preserves mappings, custom settings, budgets and canonical task authority')

    def journey(label, call):
        caps=ok(call('crm_status',{'section':'capabilities'}))
        assert len(caps['tools'])==20 and caps['approval_policy']['mode']=='approval', caps
        for tool,args in [('crm_revenue',{'op':'forecast'}),('crm_marketing',{'op':'engagement'}),('crm_learning',{'op':'win_score'})]:
            ok(call(tool,args))
        entity=ok(call('crm_get_entity',{'id':'existing:company-1'}))
        assert 'Synthetic Company' in json.dumps(entity)
        tasks=ok(call('crm_tasks',{'op':'list'}))
        assert 'source-1' in json.dumps(tasks) and 'canonical' in json.dumps(tasks), tasks
        # Domain refuses external entity writes even with broad tool permissions.
        denied=call('crm_save_entity',{'key':label+'-no-write','entity':{'kind':'person','name':'Forbidden'}})
        assert not denied['ok'], denied
        deal=ok(call('crm_save_opportunity',{'key':label+'-deal','opportunity':{'title':'Synthetic approval check','stage':'lead','currency':'USD','amount_minor':100}}))['value']
        action=ok(call('crm_actions',{'op':'plan','key':label+'-plan','plan':{'opportunity_id':deal['id'],'channel':'email','recipient':'fixture@example.test','body':'Synthetic message; never sent'}}))['value']
        assert action['state']=='awaiting_approval',action
        approval=call('crm_actions',{'op':'approve','key':label+'-self-approve','approve':{'action_id':action['id'],'payload_hash':action['payload_hash'],'decision':'approve','note':'Agent must not grant owner authority'}})
        assert not approval['ok'] and approval['error']['code']=='forbidden',approval
        dispatch=call('crm_actions',{'op':'dispatch','key':label+'-dispatch','dispatch':{'action_id':action['id'],'payload_hash':action['payload_hash']}})
        assert not dispatch['ok'] and dispatch['error']['code'] in ('approval_required','forbidden'),dispatch
        checks.append(label+': 20 tools, optional modules, external reads/write denial, owner approval and dispatch gates')

    # This CLI helper intentionally accepts application errors for negative cases.
    def call(tool,args):
        p=subprocess.run([binary,'call','--workspace',str(ws),'--token-file',str(ws/'grokbot.token'),'--tool',tool],
            input=json.dumps(args),text=True,capture_output=True,timeout=20)
        r=json.loads(p.stdout); assert (p.returncode==0)==r['ok']; return r
    journey('CLI',call)
    generated=json.loads((ws/'mcp.json').read_text())['mcpServers']['agentic-crm']
    def mcp(command,probe,expected):
        proc=subprocess.Popen(command,stdin=subprocess.PIPE,stdout=subprocess.PIPE,stderr=subprocess.PIPE,text=True,bufsize=1)
        sel=selectors.DefaultSelector(); sel.register(proc.stdout,selectors.EVENT_READ); seq=0
        def request(method,params):
            nonlocal seq
            seq+=1; proc.stdin.write(json.dumps({'jsonrpc':'2.0','id':seq,'method':method,'params':params})+'\n'); proc.stdin.flush()
            deadline=time.monotonic()+15
            while time.monotonic()<deadline:
                assert sel.select(max(0,deadline-time.monotonic())), 'MCP timeout'
                line=proc.stdout.readline(); assert line,'MCP exited'; r=json.loads(line)
                if r.get('id')==seq:
                    assert 'error' not in r,r
                    return r['result']
            raise AssertionError('MCP timeout')
        try:
            request('initialize',{'protocolVersion':'2025-11-25','capabilities':{},'clientInfo':{'name':'portable-profile-test','version':'1'}})
            proc.stdin.write('{"jsonrpc":"2.0","method":"notifications/initialized"}\n');proc.stdin.flush()
            names=sorted(t['name'] for t in request('tools/list',{})['tools'])
            assert {'crm_search','crm_get_entity','crm_status'} <= set(names)
            assert len(names)==20 if expected==20 else len(names)<20
            probe(lambda tool,args:request('tools/call',{'name':tool,'arguments':args})['structuredContent'])
            return names
        finally:
            sel.close();proc.stdin.close()
            try: proc.wait(timeout=5)
            except subprocess.TimeoutExpired:proc.kill();proc.wait(timeout=5)

    mcp([generated['command'],*generated['args']],lambda client: journey('MCP',client),20)

    sock=socket.socket();sock.bind(('127.0.0.1',0));port=sock.getsockname()[1];sock.close()
    server=subprocess.Popen([binary,'serve','--workspace',str(ws),'--port',str(port)],stdout=subprocess.DEVNULL,stderr=subprocess.PIPE)
    token=(ws/'grokbot.token').read_text().strip()
    def http(tool,args):
        req=urllib.request.Request(f'http://127.0.0.1:{port}/api/tools/{tool}',json.dumps(args).encode(),{'Authorization':'Bearer '+token,'Content-Type':'application/json'})
        try:
            with urllib.request.urlopen(req,timeout=5) as response:return json.load(response)
        except urllib.error.HTTPError as e:return json.load(e)
    try:
        deadline=time.monotonic()+10
        while True:
            try:ok(http('crm_status',{}));break
            except urllib.error.URLError:
                assert time.monotonic()<deadline;time.sleep(.05)
        journey('HTTP',http)
    finally:
        server.terminate();server.wait(timeout=5)
    run(['work','--workspace',str(ws),'--token-file',str(ws/'tokens/worker.token'),'--once'])
    readiness=ok(call('crm_status',{'section':'readiness'}))
    # Go RFC3339Nano omits trailing zeros; Python 3.9 accepts only 3/6 fractional digits.
    stamp=re.sub(r'\.(\d{1,9})Z$',lambda m:'.'+m.group(1).ljust(6,'0')[:6]+'Z',readiness['background_worker_last_cycle'])
    heartbeat=datetime.datetime.fromisoformat(stamp.replace('Z','+00:00'))
    assert abs((datetime.datetime.now(datetime.timezone.utc)-heartbeat).total_seconds())<30,readiness
    checks.append('real worker process completes a full-profile cycle and records its heartbeat')
    for path,digest in before.items():assert hashlib.sha256(pathlib.Path(path).read_bytes()).hexdigest()==digest,path
    checks.append('all transports leave external notes, source config and task snapshot byte-identical')

    actual['modules']['learning']=False;(ws/'config.json').write_text(json.dumps(actual))
    assert 'module_disabled:learning' in doctor(ws,False)['profile_readiness']['blockers']
    actual['modules']['learning']=True;(ws/'config.json').write_text(json.dumps(actual))
    snapshot.write_text(json.dumps({'generated_at':'2000-01-01T00:00:00Z','tasks':[]}))
    assert 'external_tasks_unavailable_or_stale' in doctor(ws,False)['profile_readiness']['blockers'];fresh()
    (brain/'People/unstable.md').write_text('---\ntitle: Missing stable identity\n---\n')
    assert 'unstable_path_identity' in doctor(ws,False)['profile_readiness']['blockers']
    (brain/'People/unstable.md').unlink()
    (brain/'Companies/duplicate.md').write_text((brain/'Companies/company.md').read_text())
    assert 'duplicate_identity' in doctor(ws,False)['profile_readiness']['blockers']
    (brain/'Companies/duplicate.md').unlink()
    checks.append('strict readiness rejects disabled modules, stale tasks, path identities and duplicates')

    # Different folder and field names use the exact same profile, without a second schema.
    other=root/'alternate';(other/'Contacts').mkdir(parents=True)
    (other/'Contacts/contact.md').write_text('---\nuid: alternate-1\nname: Synthetic Alternate\n---\n')
    altcfg=root/'alternate.json';altcfg.write_text(json.dumps({'mode':'markdown','root':'alternate','namespace':'alternate','mappings':[{'folder':'Contacts','kind':'person','name_field':'name','id_field':'uid'}]}))
    altws=root/'alternate-workspace';setup(altws,'--brain-config',str(altcfg),'--native-tasks','--agents','seller:sales,ops:crm_manager')
    assert doctor(altws)['profile_readiness']['configuration_ready']
    assert not (altws/'grokbot.token').exists() and (altws/'tokens/seller.mcp.json').exists()
    checks.append('alternate mapping and runtime-neutral scoped identities use the same profile')

    def recovery(space,token,note,query,update=None):
        def inspect(target):
            result=[]
            def probe(client):
                found=ok(client('crm_search',{'query':query}))
                assert found['total']==1,found
                entity_id=found['items'][0]['id']
                assert query in json.dumps(ok(client('crm_get_entity',{'id':entity_id})))
                caps=ok(client('crm_status',{'section':'capabilities'}))
                assert caps['approval_policy']['mode']=='approval'
                deal=ok(client('crm_save_opportunity',{'key':'recovery-linked-deal','opportunity':{
                    'title':'Recovery probe','entity_id':entity_id,'stage':'lead','currency':'USD','amount_minor':100
                }}))['value']
                assert deal['entity_id']==entity_id
                result.append((entity_id,deal['id'],sorted(caps['tools'])))
            tools=mcp([binary,'mcp','--workspace',str(target),'--token-file',str(token)],probe,20 if space!=altws else 'scoped')
            return result[0],tools
        original=inspect(space)
        if update:
            query=update()
            renamed=note
        else:
            renamed=note.rename(note.with_name('renamed.md'))
        content=renamed.read_bytes()
        assert inspect(space)==original
        key=root/(space.name+'.key')
        recipient=run(['backup-keygen','--out',str(key)])['recipient']
        sealed=root/(space.name+'-sealed')
        cfgpath=space/'config.json'
        config=json.loads(cfgpath.read_text())
        config['backup']={'dir':str(sealed),'recipients':[recipient]}
        cfgpath.write_text(json.dumps(config))
        archive=sealed/run(['backup','--workspace',str(space)])['file']
        restored=root/(space.name+'-restored')
        if space==native:
            renamed.rename(root/'offline.md')
        run(['restore','--from',str(archive),'--identity',str(key),'--workspace',str(restored)])
        assert not (restored/'grokbot.token').exists() and not list(restored.rglob('*.token'))
        assert (space/'policy.json').read_bytes()==(restored/'policy.json').read_bytes()
        assert inspect(restored)==original
        assert doctor(restored)['profile_readiness']['configuration_ready']
        if space==native:
            assert not renamed.exists()
            assert next((restored/'brain').rglob('renamed.md')).read_bytes()==content
        else:
            assert renamed.read_bytes()==content and (renamed==note or not note.exists())
            assert not list(restored.rglob(renamed.name))
        checks.append(space.name+': stable MCP identity, scoped policy and approval mode after rename and encrypted restore')

    recovery(native,native/'grokbot.token',next((native/'brain').rglob('*.md')),'Synthetic Native')
    recovery(ws,ws/'grokbot.token',brain/'People/person.md','Synthetic Person')
    recovery(altws,altws/'tokens/seller.token',other/'Contacts/contact.md','Synthetic Alternate')

    projection=root/'projection'
    projection.mkdir()
    feed=projection/'entities.json'
    def publish(revision):
        name='Synthetic Projection '+str(revision)
        row=dict(id='one',kind='person',name=name,revision=revision,deleted=False,status='active',confidentiality='public')
        feed.write_text(json.dumps(dict(version=1,namespace='people',cursor=revision,entities=[row],
                                        generated_at=datetime.datetime.now(datetime.timezone.utc).isoformat())))
        return name
    first=publish(1)
    projected=root/'json-workspace'
    mapping=root/'projection.json'
    mapping.write_text(json.dumps(dict(mode='json',root=str(projection),namespace='people',tasks=dict(mode='native'))))
    setup(projected,'--brain-config',str(mapping))
    recovery(projected,projected/'grokbot.token',feed,first,lambda:publish(2))

assert len(checks)==14,checks
print(json.dumps({'passed':len(checks),'checks':checks}))
