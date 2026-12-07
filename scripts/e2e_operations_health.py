#!/usr/bin/env python3
"""Runtime root/writer boundaries and deterministic host deadline monitoring."""
import copy
import hashlib
import json
from pathlib import Path
import socket
import selectors
import sqlite3
import subprocess
import sys
import tempfile
import time

binary=str(Path(sys.argv[1]).resolve());repo=Path(__file__).resolve().parents[1]
checks=[]
with tempfile.TemporaryDirectory(prefix='crm-health-e2e-') as temp:
    root=Path(temp);ws=root/'workspace'
    subprocess.run([binary,'init','--workspace',str(ws)],check=True,capture_output=True)
    token=root/'fixture.token';token.write_text('synthetic-health-token');token.chmod(0o600)
    (ws/'policy.json').write_text(json.dumps({'principals':[{'id':'fixture','role':'sales','token_sha256':hashlib.sha256(token.read_bytes()).hexdigest()}]}))
    cfgpath=ws/'config.json';initial=json.loads(cfgpath.read_text())
    broken=dict(initial,root='missing-brain');cfgpath.write_text(json.dumps(broken))
    def cli(tool,payload):
        return subprocess.run([binary,'call','--workspace',str(ws),'--token-file',str(token),'--tool',tool],input=json.dumps(payload),capture_output=True,text=True,timeout=20)
    for tool,payload in [('crm_tasks',{'op':'list'}),('crm_save_entity',{'key':'bad-root','entity':{'kind':'person','name':'Synthetic'}})]:
        result=cli(tool,payload)
        assert result.returncode!=0 and not (ws/'missing-brain').exists() and not (ws/'crm.db').exists(),(result.stdout,result.stderr)
    checks.append('Missing configured root fails before database creation; writer never recreates it')
    cfgpath.write_text(json.dumps(initial))
    missing_workspace=root/'absent-workspace'
    r=subprocess.run([binary,'call','--workspace',str(missing_workspace),'--config',str(cfgpath),'--tool','crm_tasks'],input='{}',capture_output=True,text=True)
    assert r.returncode!=0 and not missing_workspace.exists()

    cfgpath.write_text(json.dumps(initial))
    assert cli('crm_tasks',{'op':'list'}).returncode==0
    native=ws/initial['root'];before={str(p.relative_to(native)):p.read_bytes() for p in native.rglob('*') if p.is_file()}
    for field in ['win_probability','engagement_score','algorithm_tier','profile_unconfigured']:
        r=cli('crm_save_entity',{'key':field,'entity':{'kind':'person','name':'Synthetic Derived','metadata':{field:'0.9'}}})
        assert r.returncode!=0,(field,r.stdout)
    assert before=={str(p.relative_to(native)):p.read_bytes() for p in native.rglob('*') if p.is_file()}
    external=dict(initial,mode='markdown');cfgpath.write_text(json.dumps(external))
    assert cli('crm_save_entity',{'key':'external','entity':{'kind':'person','name':'Synthetic External'}}).returncode!=0
    assert before=={str(p.relative_to(native)):p.read_bytes() for p in native.rglob('*') if p.is_file()}
    checks.append('External brain unchanged and unapproved derived metadata rejected')
    cfgpath.write_text(json.dumps(initial))
    sock=socket.socket();sock.bind(('127.0.0.1',0));port=sock.getsockname()[1];sock.close()
    server=subprocess.Popen([binary,'serve','--workspace',str(ws),'--port',str(port)],stdout=subprocess.DEVNULL,stderr=subprocess.PIPE)
    def remote(tool,args):
        return subprocess.run([binary,'call','--remote',f'http://127.0.0.1:{port}','--token-file',str(token),'--tool',tool],input=json.dumps(args),capture_output=True,text=True,timeout=20)
    try:
        deadline=time.monotonic()+10
        while remote('crm_status',{}).returncode:
            assert time.monotonic()<deadline;time.sleep(.05)
        offline=root/'brain-offline';native.rename(offline)
        for tool,args in [('crm_tasks',{'op':'list'}),('crm_save_entity',{'key':'runtime','entity':{'kind':'person','name':'Synthetic'}})]:
            response=remote(tool,args)
            assert response.returncode!=0 and 'source_unavailable' in response.stdout and not native.exists(),response.stdout
        # Recovery discovery does not claim that any business data was checked.
        assert remote('crm_status',{'section':'session'}).returncode==0
        offline.rename(native)
        assert remote('crm_tasks',{'op':'list'}).returncode==0
    finally:server.terminate();server.wait(timeout=5)
    checks.append('Already-running HTTP service fails when root disappears and recovers without replacement storage')

    # Direct CLI worker execution bypasses the HTTP tool dispatcher.
    worker_token=root/'worker.token';worker_token.write_text('synthetic-health-worker');worker_token.chmod(0o600)
    policy=json.loads((ws/'policy.json').read_text());policy['principals'].append({'id':'worker','role':'worker','token_sha256':hashlib.sha256(worker_token.read_bytes()).hexdigest()});(ws/'policy.json').write_text(json.dumps(policy))
    worker_cfg=dict(initial,modules={'intelligence':False,'outbound':False});cfgpath.write_text(json.dumps(worker_cfg))
    worker=subprocess.Popen([binary,'work','--workspace',str(ws),'--token-file',str(worker_token),'--interval','1s'],stdout=subprocess.PIPE,stderr=subprocess.PIPE,text=True,bufsize=1)
    sel=selectors.DefaultSelector();sel.register(worker.stdout,selectors.EVENT_READ)
    def cycle():
        assert sel.select(10),'worker timeout'
        line=worker.stdout.readline();assert line,'worker exited'
        return json.loads(line)
    try:
        assert cycle()['ok']
        with sqlite3.connect(ws/'crm.db') as db:stamp=db.execute("SELECT at FROM worker_status WHERE actor='worker'").fetchone()[0]
        offline=root/'worker-brain-offline';native.rename(offline)
        failure=cycle();assert not failure['ok'] and failure['error']['code']=='source_unavailable',failure
        with sqlite3.connect(ws/'crm.db') as db:assert db.execute("SELECT at FROM worker_status WHERE actor='worker'").fetchone()[0]==stamp
        assert not native.exists();offline.rename(native)
        assert cycle()['ok']
    finally:
        sel.close();worker.terminate();worker.wait(timeout=5)
        if not native.exists() and offline.exists():offline.rename(native)
    cfgpath.write_text(json.dumps(initial))
    checks.append('Continuous CLI worker reports missing root without advancing healthy heartbeat and resumes after restore')

    config=root/'operations.json';state=root/'health-state.json'
    template=json.loads((repo/'examples/operations/operations.template.json').read_text())
    routine=copy.deepcopy(next(r for r in template['routines'] if r['kind']=='owner_report'))
    routine.update(enabled=True,schedule={'at':'09:00','weekdays':[0,1,2,3,4,5,6]},depends_on=[],sources=[])
    routine['monitoring']={'enabled':True,'since':'2026-12-04T00:00:00Z','max_delay_seconds':600,'alert_route_ref':'synthetic-alert-route'}
    template.update(timezone='UTC',routines=[routine]);config.write_text(json.dumps(template))
    def host(command,at,extra=(),expected=0):
        p=subprocess.run([sys.executable,str(repo/'scripts/agent_ops.py'),command,'--manifest',str(config),'--state',str(state),'--now',at,*extra],capture_output=True,text=True,timeout=20)
        assert p.returncode==expected,(p.returncode,p.stdout,p.stderr)
        return json.loads(p.stdout)
    before=host('health','2026-12-04T09:09:00Z',expected=2)
    assert before['status']=='awaiting_first_deadline' and not state.exists() and not state.with_name(state.name+'.lock').exists()
    due=host('health','2026-12-04T09:10:00Z',expected=2)
    assert due['status']=='attention' and due['alerts'][0]['deadline']=='2026-12-04T09:10:00Z'
    later=host('health','2026-12-05T00:01:00Z',expected=2)
    assert due['alerts'][0]['alert_id']==later['alerts'][0]['alert_id']
    assert not state.exists()
    checks.append('First-deadline, cross-midnight overdue detection and stable alert IDs without state creation')
    job=host('poll','2026-12-04T09:10:00Z')['jobs'][0]
    evidence=root/'evidence.json';evidence.write_text(json.dumps({'result_refs':['synthetic-delivery-receipt']}))
    host('finish','2026-12-04T09:11:00Z',['--run-id',job['run_id'],'--outcome','worked','--evidence',str(evidence)])
    state_before=state.read_bytes()
    healthy=host('health','2026-12-04T09:12:00Z')
    assert healthy['status']=='ok' and healthy['delivery_status']=='not_attempted' and state.read_bytes()==state_before
    next_day=host('health','2026-12-05T09:10:00Z',expected=2)
    assert next_day['alerts'][0]['alert_id']!=due['alerts'][0]['alert_id']
    saved=json.loads(state_before);name=routine['id']
    saved['routines'][name]['evidence']={};state.write_text(json.dumps(saved))
    assert host('health','2026-12-04T09:12:00Z',expected=2)['status']=='attention'
    state.write_bytes(state_before)
    checks.append('Reported completion requires references; health read preserves state and next missed slot alerts')
    interval=copy.deepcopy(template);interval['routines'][0]['schedule']={'every_seconds':300};interval['routines'][0]['monitoring']['since']='2026-12-04T09:00:00Z';config.write_text(json.dumps(interval));state.unlink()
    assert host('health','2026-12-04T09:10:00Z',expected=2)['alerts']
    disabled=copy.deepcopy(template);disabled['routines'][0]['monitoring']['enabled']=False;config.write_text(json.dumps(disabled))
    assert host('health','2026-12-04T09:12:00Z',expected=2)['status']=='not_configured'
    invalid=copy.deepcopy(template);invalid['routines'][0]['monitoring']['max_delay_seconds']=True;config.write_text(json.dumps(invalid))
    host('health','2026-12-04T09:12:00Z',expected=1)
    for activation in (None,'',False,0):
        invalid=copy.deepcopy(template);invalid['routines'][0]['monitoring']['since']=activation;config.write_text(json.dumps(invalid))
        host('health','2026-12-04T09:12:00Z',expected=1)
    config.write_text(json.dumps(template));state.write_text('{bad-json')
    host('health','2026-12-04T09:12:00Z',expected=1)
    checks.append('Interval deadlines, disabled monitoring and malformed state/config fail explicitly')
print(json.dumps({'passed':len(checks),'checks':checks,'provider_calls':0,'model_calls':0}))
