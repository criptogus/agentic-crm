#!/usr/bin/env python3
"""Host coordination and real scoped CRM writes, isolated synthetic fixtures."""
import copy, json, pathlib, subprocess, sys, tempfile
from concurrent.futures import ThreadPoolExecutor
from datetime import timedelta
import agent_ops as ops

binary = str(pathlib.Path(sys.argv[1]).resolve())
repo = pathlib.Path(__file__).resolve().parents[1]
with tempfile.TemporaryDirectory(prefix='crm-agent-ops-') as tmp:
    root = pathlib.Path(tmp); ws = root/'crm'; state = root/'state.json'; config = root/'operations.json'
    m = json.loads((repo/'examples/operations/operations.template.json').read_text())
    config.write_text(json.dumps(m)); now = ops.utc('2026-12-04T12:00:00Z')
    def host(command, at=now, extra=(), success=True):
        p = subprocess.run([sys.executable, str(repo/'scripts/agent_ops.py'), command, '--manifest', str(config), '--state', str(state), '--now', ops.iso(at), *extra], capture_output=True, text=True, timeout=30)
        assert (p.returncode == 0) == success, (p.stdout,p.stderr)
        return json.loads(p.stdout)
    assert host('poll')['status']=='not_configured'
    m['sources'][0].update(enabled=True, authorized=True, connector='synthetic', binding='fixture-inbound')
    for r in m['routines'][:3]: r['enabled']=True
    config.write_text(json.dumps(m))
    with ThreadPoolExecutor(max_workers=2) as pool:
        polls=list(pool.map(lambda _: host('poll'), range(2)))
    jobs=[j for p in polls for j in p['jobs']]
    assert len(jobs)==1 and jobs[0]['kind']=='ingest'
    job=jobs[0]
    def finish(evidence, outcome='worked', at=now, success=True, run_id=job['run_id']):
        f=root/'evidence.json'; f.write_text(json.dumps(evidence))
        return host('finish',at, ['--run-id',run_id,'--outcome',outcome,'--evidence',str(f)],success)
    changed={'sources':[{'id':'inbound','cursor':'revision-1','changed':True}], 'result_refs':['fixture']}
    finish(changed,success=False)
    finish(changed,'idle',success=False)
    assert not json.loads(state.read_text())['cursors']
    subprocess.run([binary,'setup','--workspace',str(ws),'--agents','leads:lead_gen,sdr:sdr,seller:sales,ops:crm_manager','--no-worker'],check=True,capture_output=True,timeout=120)
    def call(agent, tool, payload, success=True):
        p=subprocess.run([binary,'call','--workspace',str(ws),'--token-file',str(ws/'tokens'/f'{agent}.token'),'--tool',tool],input=json.dumps(payload),text=True,capture_output=True,timeout=30)
        result=json.loads(p.stdout)
        if success is None: return result
        assert result['ok']==success,result
        return result.get('data')
    payload={'key':'synthetic-inbound-record-1-revision-1','entity':{'kind':'person','name':'Synthetic Inbound','metadata':{'email':'inbound@example.test'}}}
    saved=call('leads','crm_save_entity',payload)
    assert call('leads','crm_save_entity',payload)['value']==saved['value']
    call('leads','crm_insights',{'op':'save'},False)
    call('ops','crm_actions',{'op':'dispatch','id':'synthetic'},False)
    changed['sources'][0]['crm_receipts']=['command:synthetic-inbound-record-1-revision-1']
    assert finish(changed)['checkpoint_committed']
    finish(changed,success=False)
    assert json.loads(state.read_text())['cursors']['inbound']['cursor']=='revision-1'
    assert {j['kind'] for j in host('poll')['jobs']}=={'qualify','follow_up'}
    later=now+timedelta(minutes=30)
    intake=next(j for j in host('poll',later)['jobs'] if j['kind']=='ingest')
    assert intake['sources'][0]['checkpoint']['cursor']=='revision-1'
    finish({'reason_code':'source_unavailable'},'blocked',later,run_id=intake['run_id'])
    assert host('poll',later)['status']=='blocked'
    assert json.loads(state.read_text())['cursors']['inbound']['cursor']=='revision-1'
    retry=host('poll',later+timedelta(minutes=16))['jobs'][0]
    finish({'sources':[{'id':'inbound','cursor':'revision-1','changed':False}]},'idle',later+timedelta(minutes=22),False,retry['run_id'])
    retry=host('poll',later+timedelta(minutes=22))['jobs'][0]
    finish({'sources':[{'id':'inbound','cursor':'revision-1','changed':False}]},'idle',later+timedelta(minutes=22),run_id=retry['run_id'])
    assert state.stat().st_mode & 0o777 == 0o600
    bad=copy.deepcopy(m); bad['routines'][2]['agent']='ops';config.write_text(json.dumps(bad)); host('validate',success=False)
    goal=dict(id='retention',metric='renewal',target_bps=8500,subject_ref='account-1',expires_at='2099-12-09T00:00:00Z')
    for routine in m['routines'][1:3]:
        routine.update(objective=goal,depends_on=[])
    m['routines'][0]['enabled']=False
    state=root/'goals.json'
    config.write_text(json.dumps(m))
    with ThreadPoolExecutor(max_workers=2) as pool:
        claims=[j for p in pool.map(lambda _:host('poll'),range(2)) for j in p['jobs']]
    assert len(claims)==1 and claims[0]['objective']==goal and not claims[0]['contact_authorized']
    assert not host('poll',now+timedelta(hours=1))['jobs']
    # Use separate copies of the same synthetic lease for independent stop paths.
    original_state=state
    original_bytes=state.read_bytes()
    state=root/'plan.json'
    def reset_plan():
        state.write_bytes(original_bytes)
    def step(seconds,revision='r1',success=True,**changes):
        evidence=root/'observation.json'
        at=now+timedelta(seconds=seconds)
        obs=dict(subject_ref=goal['subject_ref'],revision=revision,observed_at=ops.iso(at),
                 authorized=True,stalled=True,commitment_conflict=False,target_met=False)
        if 'review_ref' in changes:
            obs['review_id']=json.loads(state.read_text())['routines'][claims[0]['routine_id']]['lease']['review_id']
        obs.update(changes)
        evidence.write_text(json.dumps(obs))
        result=host('plan',at,['--run-id',claims[0]['run_id'],'--evidence',str(evidence)],success)
        if result['status']!='error':
            assert not result['contact_authorized'] and bool(result['steps'])==success,result
        return result
    reset_plan()
    first_review=step(1)['steps'][0]
    assert first_review['kind']=='review_stall'
    assert step(1,success=False)['status']=='refresh_required'
    assert step(2,success=False)['status']=='error'
    assert step(3,review_ref='review-1')['steps'][0]['depends_on']==['review-1']
    assert step(4,'r2')['invalidate_prior']
    assert step(5,'r2',False,review_id=first_review['review_id'],review_ref='old')['status']=='error'
    assert step(5,'r2',review_ref='review-2')['steps'][0]['max_model_calls']==1
    assert step(6,'r3')['status']=='replanned'
    assert step(7,'r3',False,review_ref='review-3')['reason_code']=='model_budget_exhausted'
    for flag,value,reason in [('authorized',False,'authority_or_configuration_changed'),
                              ('commitment_conflict',True,'resolve_commitments'),
                              ('target_met',True,'target_met'),('stalled',False,'no_stall')]:
        reset_plan()
        step(1)
        assert step(2,success=False,**{flag:value})['reason_code']==reason
        assert step(3,success=False)['reason_code']==reason
    reset_plan()
    step(1)
    assert step(61)['invalidate_prior']
    assert step(120,success=False)['reason_code']=='deadline'
    reset_plan()
    assert step(65,success=False,observed_at=ops.iso(now))['status']=='refresh_required'
    for i in range(5): step(66+i,'rev'+str(i))
    assert step(72,'last',False)['reason_code']=='item_budget_exhausted'
    state=original_state
    review=root/'review.json'
    review.write_text(json.dumps(dict(resolution='verified_no_effect',review_ref='review-1')))
    args=['--run-id',claims[0]['run_id'],'--evidence',str(review)]
    host('reconcile',now,args,False)
    host('reconcile',now+timedelta(hours=1),args)
    host('reconcile',now+timedelta(hours=1),args,False)
    next_jobs=host('poll',now+timedelta(hours=1))['jobs']
    assert len(next_jobs)==1
    binding=claims[0]['action_binding']
    assert next_jobs[0]['action_binding']==binding
    cfg=ws/'config.json'
    cfg.write_text(json.dumps({**json.loads(cfg.read_text()),'execution':{'mode':'autonomous'}}))
    agents=['seller','sdr']
    requests={}
    for agent in agents:
        deal=call(agent,'crm_save_opportunity',dict(key='deal-'+agent,opportunity=dict(title='Synthetic '+agent,stage='lead',currency='USD',amount_minor=100)))['value']
        plan=dict(**binding,opportunity_id=deal['id'],channel='email',recipient='test@example.test',body='Test '+agent)
        for n,change in enumerate([dict(objective_key='bad'),dict(objective_expires_at='2000-01-01T00:00:00Z'),dict(scheduled_for=binding['objective_expires_at'])]):
            call(agent,'crm_actions',dict(op='plan',key=f'invalid-{agent}-{n}',plan={**plan,**change}),False)
        action=call(agent,'crm_actions',dict(op='plan',key='plan-'+agent,plan=plan))['value']
        requests[agent]=dict(op='dispatch',key='dispatch-'+agent,dispatch=dict(action_id=action['id'],payload_hash=action['payload_hash']))
    def dispatch(agent):
        return call(agent,'crm_actions',requests[agent],None)
    with ThreadPoolExecutor(max_workers=2) as pool:
        results=dict(zip(agents,pool.map(dispatch,agents)))
    assert sum(r['ok'] for r in results.values())==1,results
    winner,loser=sorted(agents,key=lambda a: not results[a]['ok'])
    grant=results[winner]['data']['value']
    assert grant['send_authorized'] and results[loser]['error']['code']=='already_dispatched',results
    assert not dispatch(winner)['data']['value']['send_authorized']
    for status in ['unknown','delivered']:
        outcome=dict(action_id=requests[winner]['dispatch']['action_id'],dispatch_token=grant['dispatch_token'],outcome=status)
        if status=='delivered': outcome['receipt_ref']='synthetic:1'
        call(winner,'crm_actions',dict(op='outcome',key='record-'+status,outcome=outcome))
        requests[loser]['key']='retry-'+status
        assert dispatch(loser)['error']['code']=='already_dispatched'

    review.write_text(json.dumps(dict(resolution='verified_complete',review_ref='review-2')))
    host('reconcile',now+timedelta(hours=2),['--run-id',next_jobs[0]['run_id'],'--evidence',str(review)])
    assert not host('poll',now+timedelta(hours=2))['jobs']
    daily=m['routines'][3]
    assert ops.slot(daily,ops.utc('2026-12-04T10:59:00Z'),ops.ZoneInfo(m['timezone'])) is None
    assert ops.slot(daily,now,ops.ZoneInfo(m['timezone']))=='2026-12-04T08:00'
    assert ops.slot(daily,ops.utc('2026-12-05T12:00:00Z'),ops.ZoneInfo(m['timezone'])) is None
print('agent operations: concurrency, intake-first, real scoped writes/replay, cursor safety, blockers, leases and timezone PASS; live host not validated')
