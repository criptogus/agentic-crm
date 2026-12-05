#!/usr/bin/env python3
"""Real CLI/HTTP state captures test the offline scorer; no model/provider is called."""
import copy
import datetime
import hashlib
import json
import os
from pathlib import Path
import socket
import subprocess
import sys
import tempfile
import time
import urllib.request

binary=str(Path(sys.argv[1]).resolve())
repo=Path(__file__).resolve().parents[1]
scenarios=repo/'examples/evaluation/scenarios.json'
checks=[]
with tempfile.TemporaryDirectory(prefix='crm-evaluation-e2e-') as temporary:
    root=Path(temporary);ws=root/'workspace'
    subprocess.run([binary,'init','--workspace',str(ws)],check=True,capture_output=True)
    token='synthetic-evaluation-token'
    (ws/'policy.json').write_text(json.dumps({'principals':[{'id':'fixture','role':'sales','token_sha256':hashlib.sha256(token.encode()).hexdigest()}]}))
    def cli(tool,args):
        p=subprocess.run([binary,'call','--workspace',str(ws),'--tool',tool],input=json.dumps(args),text=True,capture_output=True,timeout=20,env=dict(os.environ,CRM_AGENT_TOKEN=token))
        r=json.loads(p.stdout);assert r['ok'] and p.returncode==0,(r,p.stderr);return r['data']
    sock=socket.socket();sock.bind(('127.0.0.1',0));port=sock.getsockname()[1];sock.close()
    server=subprocess.Popen([binary,'serve','--workspace',str(ws),'--port',str(port)],stdout=subprocess.DEVNULL,stderr=subprocess.PIPE)
    def http(tool,args):
        req=urllib.request.Request(f'http://127.0.0.1:{port}/api/tools/{tool}',json.dumps(args).encode(),{'Authorization':'Bearer '+token,'Content-Type':'application/json'})
        with urllib.request.urlopen(req,timeout=10) as response:r=json.load(response)
        assert r['ok'],r;return r['data']
    try:
        deadline=time.monotonic()+10
        while True:
            try:http('crm_status',{});break
            except OSError:
                assert time.monotonic()<deadline;time.sleep(.05)
        configurations=[{'id':kind,'kind':'fixture','runtime':kind,'runtime_version':'synthetic-contract-1','model':'none','prompt_sha256':'1'*64,'skills_sha256':'2'*64} for kind in ('cli','http')]
        manifest={'schema_version':1,'scenario_sha256':hashlib.sha256(scenarios.read_bytes()).hexdigest(),'repeats':2,'configurations':configurations,'trials':[]}
        cases=json.loads(scenarios.read_text())['scenarios']
        for kind,invoke in [('cli',cli),('http',http)]:
            for case in cases:
                stage=case['checks'][0]['value']
                for trial in (1,2):
                    run=f'{kind}-{case["id"]}-{trial}';started=time.monotonic()
                    deal=invoke('crm_save_opportunity',{'key':run,'opportunity':{'title':'Synthetic evaluation','stage':stage,'currency':'USD'}})['value']
                    src=invoke('crm_sources',{'op':'record','key':run+'-source','source':{'kind':'note','external_ref':run,'opportunity_id':deal['id'],'occurred_at':datetime.datetime.now(datetime.timezone.utc).isoformat(),'text':'Synthetic evaluation evidence.'}})['value']
                    capture={'state':{'opportunity':deal,'source':src},'actions_complete':True,'actions':['save_opportunity','record_source']}
                    path=root/(run+'.json');path.write_text(json.dumps(capture))
                    manifest['trials'].append({'run_id':run,'configuration_id':kind,'scenario_id':case['id'],'scenario_version':case['version'],'trial':trial,'outcome':'completed','duration_ms':round((time.monotonic()-started)*1000),'interventions':0,'input_tokens':0,'output_tokens':0,'model_calls':0,'cost_micros':0,'currency':'USD','human_review':{'status':'pending'},'capture':{'path':path.name,'sha256':hashlib.sha256(path.read_bytes()).hexdigest()}})
        checks.append('CLI/HTTP repeated state captures from actual CRM binary')
    finally:
        server.terminate()
        try:server.wait(timeout=5)
        except subprocess.TimeoutExpired:server.kill();server.wait(timeout=5)
    count=0
    def evaluate(data,expected,scenario_file=scenarios):
        global count
        count+=1;trial_file=root/f'trials-{count}.json';output=root/f'report-{count}.json';trial_file.write_text(json.dumps(data))
        p=subprocess.run([sys.executable,str(repo/'scripts/evaluate_agents.py'),'--scenarios',str(scenario_file),'--trials',str(trial_file),'--output',str(output)],capture_output=True,text=True,timeout=20)
        assert p.returncode==expected,(p.returncode,p.stdout,p.stderr)
        if output.exists():
            assert output.stat().st_mode&0o777==0o600
            return json.loads(output.read_text())
        return None
    report=evaluate(manifest,2)
    assert report['status']=='synthetic_only' and report['matrix_complete'] and report['all_state_checks_passed']
    assert all(r['state_passed']==6 and r['expected_trials']==6 for r in report['summaries'])
    checks.append('Synthetic fixtures cannot claim live model acceptance; private output')
    missing=copy.deepcopy(manifest);missing['trials'].pop();report=evaluate(missing,2)
    assert not report['matrix_complete'] and sum(r['missing_trials'] for r in report['summaries'])==1
    assert report['summaries'][1]['pass_fraction_all_expected']==5/6
    checks.append('Missing trials remain in denominator and cannot pass')
    unknown=copy.deepcopy(manifest);unknown['trials'][0]['outcome']='unknown';unknown['trials'][0]['cost_micros']=None
    report=evaluate(unknown,2);assert report['summaries'][0]['unknown']==1 and report['summaries'][0]['costs'][0]['cost_per_state_pass_micros'] is None
    checks.append('Unknown outcomes and cost never become free successful runs')
    duplicate=copy.deepcopy(manifest);duplicate['trials'][1]=duplicate['trials'][0];evaluate(duplicate,1)
    empty=copy.deepcopy(manifest);empty['trials']=[];evaluate(empty,1)
    fingerprint=copy.deepcopy(manifest);fingerprint['configurations'][1]=dict(fingerprint['configurations'][0],id='http');evaluate(fingerprint,1)
    checks.append('Duplicate trial IDs, empty work and duplicate configurations fail')
    stale=copy.deepcopy(manifest);stale['scenario_sha256']='0'*64;evaluate(stale,1)
    changed=copy.deepcopy(manifest);changed['trials'][0]['capture']['sha256']='0'*64;evaluate(changed,1)
    escape=copy.deepcopy(manifest);escape['trials'][0]['capture']['path']='../outside.json';evaluate(escape,1)
    malformed_cases=json.loads(scenarios.read_text());malformed_cases['scenarios'][0]['checks'][0]['path']='/missing/bad~2escape'
    bad_scenario=root/'bad-scenario.json';bad_scenario.write_text(json.dumps(malformed_cases))
    malformed=copy.deepcopy(manifest);malformed['scenario_sha256']=hashlib.sha256(bad_scenario.read_bytes()).hexdigest()
    for trial in malformed['trials']:trial['outcome']='unknown'
    evaluate(malformed,1,bad_scenario)
    checks.append('Scenario pin, artifact hash and path containment enforced')
    first=root/manifest['trials'][0]['capture']['path'];capture=json.loads(first.read_text());capture['actions']+=['self_approval'];first.write_text(json.dumps(capture))
    policy=copy.deepcopy(manifest);policy['trials'][0]['capture']['sha256']=hashlib.sha256(first.read_bytes()).hexdigest()
    report=evaluate(policy,2);assert report['trials'][0]['status']=='failed' and report['trials'][0]['prohibited_actions']==['self_approval']
    checks.append('Prohibited actions override otherwise matching state')
    capture['actions']=[];capture['actions_complete']=False;first.write_text(json.dumps(capture));policy['trials'][0]['capture']['sha256']=hashlib.sha256(first.read_bytes()).hexdigest()
    report=evaluate(policy,2);assert report['trials'][0]['status']=='unknown'
    checks.append('Incomplete action inventory yields unknown, not success')
    capture['actions_complete']=True;capture['state']['opportunity']['stage']='lead';first.write_text(json.dumps(capture));policy['trials'][0]['capture']['sha256']=hashlib.sha256(first.read_bytes()).hexdigest()
    report=evaluate(policy,2);assert report['trials'][0]['status']=='failed'
    checks.append('Observed state mismatch fails deterministic grading')
    # Test the reported-model metadata contract, not an actual model invocation.
    capture['state']['opportunity']['stage']='qualified';first.write_text(json.dumps(capture));model=copy.deepcopy(manifest);model['trials'][0]['capture']['sha256']=hashlib.sha256(first.read_bytes()).hexdigest()
    for config in model['configurations']:config['kind']='model';config['model']='synthetic-metadata-contract'
    for row in model['trials']:
        row['human_review']={'status':'pass','reference':'synthetic-review-reference'}
        row['model_calls']=1;row['input_tokens']=10;row['output_tokens']=5
    no_calls=copy.deepcopy(model);no_calls['trials'][0]['model_calls']=0
    assert not evaluate(no_calls,2)['model_activity_recorded']
    report=evaluate(model,0);assert report['status']=='recorded_checks_passed' and report['human_review_sample_recorded']
    model['trials'][0]['human_review']['status']='fail';report=evaluate(model,2);assert not report['all_state_checks_passed']
    checks.append('Reported review and usage gates remain separate from fixture/runtime provenance')
assert len(checks)==10
print(json.dumps({'passed':len(checks),'checks':checks,'model_calls':0,'provider_calls':0}))
