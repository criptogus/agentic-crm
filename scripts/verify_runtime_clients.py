#!/usr/bin/env python3
"""Disposable real client registration checks. No model turns or production profiles."""
import argparse
import json
import os
from pathlib import Path
import signal
import subprocess
import tempfile


def check(condition, label):
    if not condition:
        raise ValueError(label)


def codex_session(env, root, replay):
    process = subprocess.Popen(['codex','app-server'], cwd=root, env=env, stdin=subprocess.PIPE,
        stdout=subprocess.PIPE, stderr=subprocess.DEVNULL, text=True)
    seq = 0
    def rpc(method, **params):
        nonlocal seq
        seq += 1
        print(json.dumps(dict(id=seq,method=method,params=params)),file=process.stdin,flush=True)
        for line in process.stdout:
            msg=json.loads(line)
            if msg.get('id')==seq and 'method' not in msg:
                check('result' in msg,method)
                return msg['result']
        raise ValueError('app server exited')
    def call(tool,args,ok=True):
        reply=rpc('mcpServer/tool/call',threadId=tid,server='agentic-crm',tool=tool,arguments=args)
        r=reply['structuredContent']
        check(r['ok'] is ok,tool)
        return r['data'] if ok else r['error']
    signal.alarm(45)
    try:
        rpc('initialize',clientInfo=dict(name='crm_probe',version='1'),capabilities=dict(experimentalApi=True))
        print('{"method":"initialized"}',file=process.stdin,flush=True)
        tid=rpc('thread/start',ephemeral=True,approvalPolicy='never',sandbox='read-only',cwd=str(root))['thread']['id']
        servers=rpc('mcpServerStatus/list',threadId=tid,serverName='agentic-crm')['data']
        check(len(servers)==1,'server count')
        info=servers[0]
        tools=set(info['tools'])
        check(info['runtimeStatus']=='connected' and info['serverInfo']['name']=='agentic-crm','connection')
        who=call('crm_status',dict(section='whoami'))
        check(who['actor']=='seller' and who['role']=='sales' and who['scopes']['brain:read']=='allow','identity')
        caps=call('crm_status',dict(section='capabilities'))
        check(caps['approval_policy']['mode']=='approval' and 'crm_backups' not in tools,'scope')
        call('crm_status',{})
        result=call('crm_search',dict(query='Visible',output=dict(fields=['items.id'],max_bytes=512)))
        check(len(result['items'])==1 and list(result['items'][0])==['id'],'bounded projection')
        check(call('crm_search',dict(query='Hidden'))['total']==0,'hidden entity')
        args=dict(key='fixture',opportunity=dict(title='Synthetic',stage='lead',currency='USD',amount_minor=100))
        deal=call('crm_save_opportunity',args)
        check(deal['replayed'] is replay,'replay')
        act=call('crm_actions',dict(op='plan',key='fixture-plan',plan=dict(opportunity_id=deal['value']['id'],
            channel='email',recipient='fixture@example.test',body='Never send')))['value']
        check(act['state']=='awaiting_approval','owner gate')
        denial=call('crm_actions',dict(op='approve',key='fixture-denied',approve=dict(action_id=act['id'],
            payload_hash=act['payload_hash'],decision='approve',note='Synthetic denial')),False)
        check(denial['code']=='forbidden','self approval')
        return deal['value']['id'],dict(server_version=info['serverInfo']['version'],tools=len(tools))
    finally:
        signal.alarm(0)
        process.terminate()
        try:
            process.wait(timeout=5)
        except subprocess.TimeoutExpired:
            process.kill()
            process.wait()


def verify(binary,client):
    with tempfile.TemporaryDirectory(prefix='crm-runtime-') as tmp:
        root=Path(tmp).resolve()
        ws=root/'ws'
        env=dict(PATH=os.environ['PATH'],HOME=str(root),CODEX_HOME=str(root/'codex'),
                 CLAUDE_CONFIG_DIR=str(root/'claude'),CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC='1')
        (root/'codex').mkdir()
        (root/'claude').mkdir()
        def run(*args,ok=True):
            p=subprocess.run(args,env=env,cwd=root,capture_output=True,text=True,timeout=35)
            check((p.returncode==0)==ok,str(args[0])+' '+str(args[1]))
            return p.stdout if ok else p.stdout+p.stderr
        version=run(client,'--version').strip()
        run(binary,'setup','--workspace',ws,'--profile','agent-full','--agents','seller:sales','--no-worker')
        cfg=json.loads((ws/'config.json').read_text())
        people=ws/cfg['root']/'people'
        for label,status in [('Visible','active'),('Hidden','archived')]:
            (people/(label+'.md')).write_text(f'---\nid: {label}\ntype: person\ntitle: {label} fixture\nstatus: {status}\n---\n')
        server=json.loads((ws/'tokens/seller.mcp.json').read_text())['mcpServers']['agentic-crm']
        command=[server['command'],*server['args']]
        check(command==[str(ws/'bin/crm'),'mcp','--workspace',str(ws),'--token-file',
                        str(ws/'tokens/seller.token')],'unexpected generated config')
        prefix=[client,'mcp']
        scope=['--scope','local'] if client=='claude' else []
        run(*prefix,'add',*scope,'other-fixture','--',*command)
        run(*prefix,'add',*scope,'agentic-crm','--',*command)
        report=dict(client=version,model_session=False,production=False)
        if client=='codex':
            first=codex_session(env,root,False)
            check(first==codex_session(env,root,True),'restart changed identity or replay')
            report.update(first[1],scoped_journey=True)
        else:
            for _ in range(2):
                status=run(*prefix,'get','agentic-crm')
                check('Connected' in status and str(ws/'tokens/seller.token') in status,'Claude connection')
            report.update(health_connected=True,scoped_journey=False)
        run(*prefix,'remove',*scope,'agentic-crm')
        absent=run(*prefix,'get','agentic-crm',ok=False)
        check('No MCP server named' in absent and 'agentic-crm' in absent,'removal')
        check(str(ws/'tokens/seller.token') in run(*prefix,'get','other-fixture'),'unrelated entry')
        run(*prefix,'remove',*scope,'other-fixture')
        return dict(report,removed=True,other_entry_preserved=True)


if __name__=='__main__':
    parser=argparse.ArgumentParser()
    parser.add_argument('binary',type=Path)
    parser.add_argument('clients',nargs='+',choices=['claude','codex'])
    args=parser.parse_args()
    def timeout(*_):
        raise TimeoutError()
    signal.signal(signal.SIGALRM,timeout)
    results={}
    for client in dict.fromkeys(args.clients):
        try:
            results[client]=verify(args.binary.resolve(strict=True),client)
        except (OSError,ValueError,KeyError,TypeError,subprocess.SubprocessError) as exc:
            results[client]={'error':type(exc).__name__,'step':str(exc)[:80] if type(exc)==ValueError else 'client'}
    print(json.dumps(results))
    raise SystemExit(int(any('error' in r for r in results.values())))
