#!/usr/bin/env python3
"""Real CRM binary + portable Hermes package; no model or live Hermes session."""
import json, os, pathlib, selectors, shutil, subprocess, sys, tempfile, time
root=pathlib.Path(__file__).resolve().parents[1]
binary=str(pathlib.Path(sys.argv[1]).resolve())
with tempfile.TemporaryDirectory(prefix='crm-hermes-e2e-') as tmp:
    tmp=pathlib.Path(tmp); ws=tmp/'CRM workspace'; home=tmp/'Hermes profile'
    subprocess.run([binary,'setup','--workspace',str(ws),'--agents','hermes:sales','--no-worker'],check=True,capture_output=True)
    home.mkdir(); (home/'config.yaml').write_text('unrelated: keep\n')
    other=home/'plugins'/'other'; other.mkdir(parents=True); (other/'sentinel').write_text('keep')
    command=[sys.executable,str(root/'adapters/hermes/install.py'),'--workspace',str(ws),'--hermes-home',str(home)]
    def install(extra=(),ok=True):
        p=subprocess.run(command+list(extra),capture_output=True,text=True,timeout=30)
        assert (p.returncode==0)==ok,(p.stdout,p.stderr)
        return json.loads(p.stdout)
    assert install(['--dry-run'])['writes'] is False
    target=home/'plugins'/'agentic-crm'; assert not target.exists()
    report=install(); assert report['status']=='installed'
    assert install()['backup'] is None
    assert (home/'config.yaml').read_text()=='unrelated: keep\n' and (other/'sentinel').read_text()=='keep'
    manifest=json.loads((target/'plugin.json').read_text()); mcp=json.loads((target/'mcp.json').read_text())
    assert manifest['name']=='agentic-crm' and mcp['mcpServers']['agentic-crm']['type']=='stdio'
    token=(ws/'tokens/hermes.token').read_text().strip()
    for path in target.rglob('*'):
        if path.is_file(): assert token.encode() not in path.read_bytes(),path
    official_source=os.environ.get('CRM_HERMES_SOURCE')
    if official_source:
        sys.path.insert(0,official_source)
        from hermes_cli.agent_plugins import load_agent_plugin
        package=load_agent_plugin(target,tmp/'plugin-data')
        assert not package.diagnostics and len(package.skills)==1,package.diagnostics
        server=package.mcp_servers['agentic-crm']
    else:
        server=mcp['mcpServers']['agentic-crm']
    args=[a.replace('${PLUGIN_ROOT}',str(target)) for a in server['args']]
    proc=subprocess.Popen([server['command']]+args,stdin=subprocess.PIPE,stdout=subprocess.PIPE,stderr=subprocess.PIPE,text=True,bufsize=1)
    sel=selectors.DefaultSelector(); sel.register(proc.stdout,selectors.EVENT_READ)
    def request(i,method,params):
        proc.stdin.write(json.dumps({'jsonrpc':'2.0','id':i,'method':method,'params':params})+'\n');proc.stdin.flush()
        deadline=time.monotonic()+20
        while time.monotonic()<deadline:
            assert sel.select(max(0,deadline-time.monotonic())),'MCP timeout'
            line=proc.stdout.readline(); assert line,'MCP process exited'
            r=json.loads(line)
            if r.get('id')==i:
                assert 'error' not in r,r
                return r['result']
        raise AssertionError('MCP timeout')
    try:
        init=request(1,'initialize',{'protocolVersion':'2025-11-25','capabilities':{},'clientInfo':{'name':'synthetic-hermes-adapter','version':'1'}})
        assert init['serverInfo']['name']=='agentic-crm'
        proc.stdin.write(json.dumps({'jsonrpc':'2.0','method':'notifications/initialized'})+'\n');proc.stdin.flush()
        tools=request(2,'tools/list',{})['tools']; assert any(t['name']=='crm_status' for t in tools)
        status=request(3,'tools/call',{'name':'crm_status','arguments':{}})['structuredContent']
        assert status['ok'] and status['data']['whoami']['actor']=='hermes'
        body={'key':'hermes-e2e','opportunity':{'title':'Hermes synthetic deal','stage':'lead','currency':'BRL'}}
        first=request(4,'tools/call',{'name':'crm_save_opportunity','arguments':body})['structuredContent']
        replay=request(5,'tools/call',{'name':'crm_save_opportunity','arguments':body})['structuredContent']
        assert first['ok'] and replay['data']['replayed'] and first['data']['value']==replay['data']['value']
        focused=request(6,'tools/call',{'name':'crm_list_opportunities','arguments':{'limit':1,'output':{'fields':['items.id'],'max_bytes':512}}})['structuredContent']
        assert focused['ok'] and list(focused['data']['items'][0])==['id']
        denied=request(7,'tools/call',{'name':'crm_actions','arguments':{'op':'approve','key':'forbidden','approve':{'action_id':'missing','payload_hash':'missing','decision':'approve'}}})
        assert denied['isError'] and denied['structuredContent']['error']['code']=='forbidden'
    finally:
        proc.stdin.close()
        try: proc.wait(timeout=5)
        except subprocess.TimeoutExpired: proc.terminate();proc.wait(timeout=5)
    (target/'local-edit').write_text('preserve')
    assert install(ok=False)['status']=='error'
    replaced=install(['--replace']); assert pathlib.Path(replaced['backup'],'local-edit').read_text()=='preserve'
    assert install(['--agent','owner'],ok=False)['status']=='error'
    original=(ws/'tokens/hermes.token').read_bytes()
    shutil.copyfile(ws/'tokens/owner.token',ws/'tokens/hermes.token')
    assert install(ok=False)['status']=='error','renamed approver credential accepted'
    (ws/'tokens/hermes.token').write_bytes(original)
    if os.name!='nt':
        (ws/'tokens/hermes.token').chmod(0o644)
        assert install(ok=False)['status']=='error'
    (ws/'tokens/hermes.token').chmod(0o600)
    missing=subprocess.run(command+['--enable'],env=dict(os.environ,PATH=''),capture_output=True,text=True,timeout=30)
    assert missing.returncode!=0 and json.loads(missing.stdout)['status']=='installed_not_enabled'
    print(json.dumps({'official_hermes_loader':bool(official_source),'passed':True,'checks':['dry run and idempotent install','unrelated configuration preserved','backup on explicit replace','no embedded token','real stdio MCP discovery and compact session','mutation replay and focused reads','agent approval denied','owner/renamed owner/private token guards'],'live_hermes_session':False}))
