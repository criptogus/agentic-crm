#!/usr/bin/env python3
"""Capture real-binary commitments, then exercise bounded offline pilot reporting."""
import copy
from datetime import datetime, timedelta, timezone
import hashlib
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile

binary = str(Path(sys.argv[1]).resolve())
repo = Path(__file__).resolve().parents[1]
checks = []
with tempfile.TemporaryDirectory(prefix='crm-pilot-e2e-') as tmp:
    root = Path(tmp)
    ws = root / 'workspace'
    subprocess.run([binary, 'setup', '--workspace', str(ws), '--agents', 'sales:sales', '--no-worker'], check=True, capture_output=True, timeout=120)
    def call(tool, payload):
        p = subprocess.run([binary, 'call', '--workspace', str(ws), '--token-file', str(ws/'tokens/sales.token'), '--tool', tool], input=json.dumps(payload), text=True, capture_output=True, timeout=30)
        result = json.loads(p.stdout)
        assert p.returncode == 0 and result['ok'], (p.stderr, result)
        return result['data']
    now = datetime.now(timezone.utc)
    yesterday = (now - timedelta(days=1)).date().isoformat()
    deal = call('crm_save_opportunity', {'key':'deal','opportunity':{'title':'Synthetic pilot','stage':'lead','currency':'USD'}})['value']
    source = call('crm_sources', {'op':'record','key':'source','source':{'kind':'meeting','external_ref':'synthetic-pilot-source','opportunity_id':deal['id'],'occurred_at':now.isoformat(),'text':'We will prepare the comparison. The comparison is ready.'}})['value']
    evidence = lambda q: [{'kind':'source','id':source['id'],'revision':source['revision'],'quote':q}]
    saved = call('crm_commitments', {'op':'save','key':'commitments','save':{'opportunity_id':deal['id'],'source_id':source['id'],'items':[{'owner':'us','description':'Prepare comparison','due':yesterday,'confidence':.9,'evidence':evidence('We will prepare the comparison.')}]}})['value']['created'][0]
    fulfilled = call('crm_commitments', {'op':'resolve','key':'resolve','resolve':{'id':saved['id'],'expected_version':saved['version'],'state':'fulfilled','resolution':'Comparison prepared','evidence':evidence('The comparison is ready.')}})['value']
    def capture(cm, filename):
        path = root / filename
        path.write_text(json.dumps({'commitment':cm}))
        return {'path':filename,'sha256':hashlib.sha256(path.read_bytes()).hexdigest()}
    entry = {'id':fulfilled['id'],'journey':'meeting_to_decision','confirmed':True,'confirmation_ref':'synthetic-review','actionable':True,'capture':capture(fulfilled,'actual-cli.json'),'policy_compliant':True,'policy_review_ref':'synthetic-policy-review','interventions':1,'incidents':0,'duration_ms':30,'cost_micros':100,'currency':'USD'}
    manifest = {'schema_version':1,'pilot_id':'synthetic-pilot','owner_ref':'synthetic-owner','kind':'fixture','start':(now-timedelta(days=7)).date().isoformat(),'end':now.date().isoformat(),'as_of':datetime.now(timezone.utc).isoformat(),'census_complete':True,'census_ref':'synthetic-census','records':[entry]}
    serial = 0
    def run(data, code):
        global serial
        serial += 1
        src, out = root/f'input-{serial}.json', root/f'output-{serial}.json'
        src.write_text(json.dumps(data))
        p = subprocess.run([sys.executable,str(repo/'scripts/pilot_report.py'),'--input',str(src),'--output',str(out)],text=True,capture_output=True,timeout=20)
        assert p.returncode == code, (p.returncode,p.stdout,p.stderr,data)
        if code == 1:
            assert not out.exists()
            return None
        assert out.stat().st_mode & 0o777 == 0o600
        result = json.loads(out.read_text())
        assert 'The comparison is ready' not in out.read_text() and 'synthetic-review' not in out.read_text()
        return result
    result = run(manifest,2)
    assert result['status']=='synthetic_only' and result['summary']['outcomes']=={'fulfilled_late':1}
    assert result['summary']['on_time_fraction_all_due']==0 and result['summary']['costs'][0]['cost_per_policy_compliant_completion_micros']==100
    checks.append('Actual binary source/commitment/resolve capture, late outcome and private aggregate')
    # Remaining boundary cases are explicitly synthetic captures, not production actions.
    start = '2020-01-01';end = '2020-01-29'
    fixture = dict(manifest,start=start,end=end,as_of='2020-02-01T00:00:00Z',records=[])
    states = [('on-time','fulfilled','2020-01-02','2020-01-02T12:00:00Z',True),('late','fulfilled','2020-01-09','2020-01-10T12:00:00Z',True),('unknown','open','2020-01-16',None,None),('cancelled','cancelled','2020-01-23',None,True),('policy','fulfilled','2020-01-24','2020-01-24T12:00:00Z',False)]
    for ident,state,due,at,policy in states:
        cm = dict(fulfilled,id=ident,state=state,due=due,created_at='2019-12-01T00:00:00Z',updated_at='2020-01-25T00:00:00Z')
        if at:cm['fulfilled_at']=at
        else:cm.pop('fulfilled_at',None)
        row = dict(entry,id=ident,capture=capture(cm,ident+'.json'),policy_compliant=policy)
        fixture['records'].append(row)
    result=run(fixture,2)
    assert result['summary']['due_commitments']==5 and result['summary']['on_time_fraction_all_due']==.2
    assert result['summary']['outcomes']['cancelled']==1 and result['summary']['outcomes']['unknown_overdue']==1
    assert [w['due_commitments'] for w in result['weeks']]==[1,1,1,2]
    assert 'unresolved_outcomes' in result['gaps'] and 'incidents_or_policy_violations' in result['gaps']
    checks.append('Four weekly denominators retain cancellations, unknowns and policy failures')
    unknown=copy.deepcopy(fixture);unknown['records'][0].update(cost_micros=None,interventions=None,incidents=None,duration_ms=None)
    unknown['records'][1]['currency']='BRL'
    result=run(unknown,2)
    costs={c['currency']:c for c in result['summary']['costs']}
    assert costs['USD']['cost_per_policy_compliant_completion_micros'] is None and costs['BRL']['known_cost_micros']==100
    assert result['summary']['interventions_per_completion'] is None and result['summary']['unknown_incident_records']==1
    assert result['summary']['incident_affected_fraction_all_due'] is None
    checks.append('Unknown costs/interventions stay unknown; currencies remain separate')
    excluded=copy.deepcopy(fixture)
    excluded['records'][0]['confirmed']=False
    excluded['records'][1].update(actionable=False,exclusion_ref='synthetic-exclusion')
    cm=dict(fulfilled,id='no-date',created_at='2019-12-01T00:00:00Z',updated_at='2020-01-25T00:00:00Z',state='open');cm.pop('due',None);cm.pop('fulfilled_at',None)
    excluded['records'].append(dict(entry,id='no-date',capture=capture(cm,'no-date.json')))
    result=run(excluded,2)
    assert result['exclusions']=={'unconfirmed':1,'not_actionable':1,'missing_due_date':1}
    assert result['summary']['due_commitments']==3
    checks.append('Explicit exclusion counts and missing-date gap')
    excluded_incident=copy.deepcopy(fixture);excluded_incident['kind']='host_reported'
    excluded_incident['records']=excluded_incident['records'][:2]
    excluded_incident['records'][1].update(confirmed=False,incidents=2,policy_compliant=False,cost_micros=500)
    result=run(excluded_incident,2)
    assert result['summary']['on_time_fraction_all_due']==1
    assert result['excluded_operational_metrics']['known_incidents']==2
    assert result['excluded_operational_metrics']['costs'][0]['known_cost_micros']==500
    assert result['excluded_operational_metrics']['known_interventions']==1
    assert 'incidents_or_policy_violations' in result['gaps']
    checks.append('Excluded work retains operational costs and incident attention without changing the due denominator')
    ready=copy.deepcopy(fixture);ready.update(kind='host_reported',records=[fixture['records'][0]])
    result=run(ready,0)
    assert result['status']=='reported_period_complete' and not result['gaps']
    gate = root/'readiness.json'
    proc = subprocess.run([sys.executable,str(repo/'scripts/strategy_review.py'),'pilot',str(root/f'input-{serial}.json'),str(gate)])
    assert proc.returncode==2 and not json.loads(gate.read_text())['ready_for_human_review']
    assert 'weekly_manifests_required' in json.loads(gate.read_text())['gaps']
    # Exercise the host contract in a disposable directory only.
    closing=dict(ready,records=[],weekly_manifests=[])
    for index in range(4):
        monday=datetime(2020,1,1,tzinfo=timezone.utc)+timedelta(days=7*index)
        boundary=monday+timedelta(days=7)
        key=f'private-record-{index}'
        cm=dict(fulfilled,id=key,due=monday.date().isoformat(),created_at='2019-12-01T00:00:00Z',
                updated_at=monday.isoformat(),fulfilled_at=monday.isoformat())
        row=dict(entry,id=key,journey=['lead_to_meeting','meeting_to_decision','won_to_followup'][index%3],
                 capture=capture(cm,f'closed-{index}.json'))
        closing['records'].append(row)
        weekly=dict(ready,start=monday.date().isoformat(),end=boundary.date().isoformat(),
                    as_of=boundary.isoformat(),records=[row])
        file=root/f'week-{index}.json'
        file.write_text(json.dumps(weekly))
        closing['weekly_manifests'].append(dict(path=file.name,sha256=hashlib.sha256(file.read_bytes()).hexdigest()))
    def review(data,expected):
        global serial
        serial+=1
        src,out=root/'closing.json',root/f'gate-{serial}.json'
        src.write_text(json.dumps(data))
        p=subprocess.run([sys.executable,str(repo/'scripts/strategy_review.py'),'pilot',str(src),str(out)],capture_output=True,timeout=20)
        assert p.returncode==expected,(p.stderr,out.read_text() if out.exists() else '')
        if expected==1:
            assert not out.exists()
            return
        assert 'private-record' not in out.read_text()
        return json.loads(out.read_text())
    complete=review(closing,0)
    assert complete['ready_for_human_review'] and len(complete['weekly_evidence'])==4
    for field,value,reason in [('cost_micros',0,'weekly_metric_reduced'),('interventions',0,'weekly_metric_reduced'),
                              ('journey','won_to_followup','weekly_cohort_changed')]:
        bad=copy.deepcopy(closing)
        bad['records'][0][field]=value
        assert reason in review(bad,2)['gaps']
    bad=copy.deepcopy(closing)
    bad['records'].pop()
    assert 'weekly_record_omitted' in review(bad,2)['gaps']
    bad=copy.deepcopy(closing)
    bad['weekly_manifests'].reverse()
    review(bad,1)
    bad=copy.deepcopy(closing)
    bad['weekly_manifests'][0]['sha256']='0'*64
    review(bad,1)
    week=json.loads((root/'week-0.json').read_text())
    first=json.loads((root/'closed-0.json').read_text())['commitment']
    earlier=dict(first,state='open')
    earlier.pop('fulfilled_at')
    week['records'][0].update(capture=capture(earlier,'previously-open.json'),cost_micros=None)
    def weekly_revision():
        file=root/'week-revised.json'
        file.write_text(json.dumps(week))
        data=copy.deepcopy(closing)
        data['weekly_manifests'][0]=dict(path=file.name,sha256=hashlib.sha256(file.read_bytes()).hexdigest())
        later=dict(first,updated_at='2020-01-10T12:00:00Z',fulfilled_at='2020-01-10T12:00:00Z')
        data['records'][0]['capture']=capture(later,'eventually-closed.json')
        return data
    assert 'unresolved_outcomes' in review(weekly_revision(),0)['weekly_evidence'][0]['original_gaps']
    week['records'][0].update(incidents=1,policy_compliant=False)
    assert {'weekly_metric_reduced','weekly_policy_violation_removed'} <= set(review(weekly_revision(),2)['gaps'])
    checks.append('Four pinned weekly censuses, closing population, costs, intervention drift and digest checks')
    # Host-reported contract test only; this does not make these fixtures live evidence.
    incomplete=copy.deepcopy(ready);incomplete['census_complete']=False
    assert run(incomplete,2)['status']=='incomplete_or_attention'
    not_closed=copy.deepcopy(ready);not_closed['as_of']='2020-01-26T00:00:00Z'
    assert 'period_not_closed' in run(not_closed,2)['gaps']
    no_due=copy.deepcopy(excluded);no_due['records']=no_due['records'][-1:];no_due['kind']='host_reported'
    assert run(no_due,2)['summary']['on_time_fraction_all_due'] is None
    checks.append('Host-reported completeness, elapsed period and no-op gates')
    empty=copy.deepcopy(ready);empty['records']=[]
    assert run(empty,0)['status']=='semana_vazia'
    empty['census_complete']=False
    assert run(empty,0)['pending_review'] is True
    checks.append('Empty census writes a valid report before and after review')
    for change in ('duplicate','hash','escape','identity','boolean','timezone','future','confirmation','symlink','offset'):
        bad=copy.deepcopy(ready)
        if change=='duplicate':bad['records']*=2
        elif change=='hash':bad['records'][0]['capture']['sha256']='0'*64
        elif change=='escape':bad['records'][0]['capture']['path']='../outside.json'
        elif change=='identity':bad['records'][0]['id']='another'
        elif change=='boolean':bad['records'][0]['cost_micros']=True
        elif change=='timezone':bad['as_of']='2020-02-01T00:00:00'
        elif change=='future':bad['as_of']='2999-01-01T00:00:00Z'
        elif change=='offset':bad['as_of']='2020-02-01T00:00:00+00:99'
        elif change=='confirmation':bad['records'][0].pop('confirmation_ref')
        elif change=='symlink':
            (root/'link.json').symlink_to(root/'on-time.json');bad['records'][0]['capture']['path']='link.json'
        run(bad,1)
    checks.append('Missing/duplicate/tampered/path/identity/typed/time/provenance rejection')
    src=root/'output-input.json';src.write_text(json.dumps(ready));out=root/'existing.json';out.write_text('preserve')
    p=subprocess.run([sys.executable,str(repo/'scripts/pilot_report.py'),'--input',str(src),'--output',str(out)],capture_output=True)
    assert p.returncode==1 and out.read_text()=='preserve'
    checks.append('Existing output is never overwritten')
    for malformed in ([None], [{}], [dict(fulfilled['evidence'][0],quote='')], [dict(fulfilled['evidence'][0],revision=7)]):
        bad=copy.deepcopy(ready)
        cm=json.loads((root/'on-time.json').read_text())['commitment'];cm['evidence']=malformed
        bad['records'][0]['capture']=capture(cm,'bad-evidence.json')
        run(bad,1)
    checks.append('Malformed proof objects cannot satisfy fulfillment evidence')
print(json.dumps({'passed':len(checks),'checks':checks,'model_calls':0,'provider_calls':0}))
