"""Exercise the public batch interface against independent synthetic customers."""
import hashlib
import json
from pathlib import Path
import subprocess
import sys
import tempfile

with tempfile.TemporaryDirectory() as directory:
    root = Path(directory)
    data = dict(kind='fixture',cutoff='2024-01-01',end='2025-01-01',as_of='2025-01-01T00:00:00Z',
                currency='USD',strategy='new',control='old',randomized=True,census_complete=True,rows=[])
    for i in range(120):
        data['rows'].append(dict(customer_ref=f'c{i}',segment='a' if i%2 else 'b',
            assigned='2023-01-01' if i<60 else '2024-01-01',arm='new' if i%4<2 else 'old',
            currency='USD',converted=bool(i%2),net_margin_minor=200 if i%4<2 else 100))
    def check(label,code=2,plan_path=None):
        src,out=root/'data.json',root/label
        src.write_text(json.dumps(data))
        cmd=[sys.executable,str(Path(__file__).with_name('strategy_review.py')),'experiment',str(src),str(out)]
        proc=subprocess.run(cmd+(['--plan',str(plan_path)] if plan_path else []))
        assert proc.returncode==code
        if code==1:
            assert not out.exists()
            return
        assert out.stat().st_mode & 0o777 == 0o600
        return json.loads(out.read_text())
    r=check('complete')
    assert r['temporal']['baseline_brier']==0.25 and r['temporal']['segment_brier']==0
    assert r['margin_comparison']['difference_minor']==100 and not r['automatic_activation']
    plan_path=root/'plan.json'
    plan={k:data[k] for k in ('cutoff','end','currency','strategy','control')}
    plan.update(schema_version=1,experiment_id='exp-42',revision='r1',registered_at='2023-12-30T12:00:00Z',
                minimum_per_arm=30,loss_limit_minor=20,minimum_gain_minor=40,
                assignments=[{k:row[k] for k in ('customer_ref','segment','assigned','arm')}
                             for row in data['rows'][60:]])
    def bind():
        plan_path.write_text(json.dumps(plan))
        data['plan_sha256']=hashlib.sha256(plan_path.read_bytes()).hexdigest()
    bind()
    check('missing-plan',1)
    def decision(label):
        result=check(label,plan_path=plan_path)
        assert 'customer_ref' not in json.dumps(result)
        assert not result['strategy_review']['automatic_rollback'] and not result['automatic_activation']
        return result['strategy_review']
    assert decision('constant')['gaps']==['degenerate_interval']
    plan['forecast']=dict(model_version='candidate-v2',baseline_snapshot_ref='snapshot-1',
                          baseline_as_of='2023-12-29T00:00:00Z',baseline_customers=100,baseline_conversions=50)
    for i,row in enumerate(plan['assignments']):
        row['probability_bps']=10000 if i%2 else 0
    bind()
    def forecast(label):
        return check(label,plan_path=plan_path)['frozen_forecast']
    assert forecast('missing-cost')['gaps']==['missing_execution_cost']
    for row in data['rows'][60:]:
        row['execution_cost_minor']=2
    f=forecast('paired')
    assert not f['gaps'] and f['cost_minor']==120 and f['scores']['paired_delta']==-0.25
    assert f['cost_by_arm']['new']==dict(n=30,total_minor=60,mean_minor=2)
    assert f['scores']['paired_hoeffding95'][0]<-0.25<f['scores']['paired_hoeffding95'][1]
    assert [b['estimates']['observed'] for b in f['scores']['calibration']]==[0,1]
    data['rows'][-1]['arm']='new'
    assert forecast('forecast-assignment-drift')['scores'] is None
    data['rows'][-1]['arm']='old'
    data['rows'][-1]['execution_cost_minor']=False
    check('invalid-cost',1,plan_path)
    data['rows'][-1]['execution_cost_minor']=2
    plan['assignments'][0]['probability_bps']=10001
    bind()
    check('invalid-probability',1,plan_path)
    plan['assignments'][0]['probability_bps']=5000
    bind()
    assert forecast('small-bins')['scores']['calibration'][0]['estimates'] is None
    data['rows'][-1]['converted']=None
    assert forecast('unresolved')['scores'] is None
    data['rows'][-1]['converted']=True
    plan['forecast']['baseline_as_of']='2024-01-02T00:00:00Z'
    bind()
    check('late-baseline',1,plan_path)
    del plan['forecast']
    for row in plan['assignments']:
        del row['probability_bps']
    bind()
    def margins(effect):
        for i,row in enumerate(data['rows'][60:]):
            row['net_margin_minor']=100+(effect if row['arm']=='new' else 0)+(i%2)*10
    margins(100)
    assert decision('gain')['decision']=='review_gain'
    margins(-20)
    assert decision('boundary')['decision']=='inconclusive'
    margins(-200)
    loss=decision('loss')
    assert loss['decision']=='review_rollback' and loss['rollback_target']=='old'
    data['rows'][-1]['segment']='a-changed'
    drift=decision('changed')
    assert drift['decision']=='withhold' and 'assignment_mismatch' in drift['gaps']
    data['rows'][-1]['segment']='a'
    missing=data['rows'].pop()
    assert 'assignment_mismatch' in decision('removed')['gaps']
    data['rows'].append(missing)
    data['randomized']=False
    assert 'unverified_design' in decision('observational')['gaps']
    data['randomized']=True
    plan['minimum_per_arm']=31
    plan_path.write_text(json.dumps(plan))
    check('altered-plan',1,plan_path)
    bind()
    assert decision('minimum')['gaps']==['insufficient_arm_size']
    plan['registered_at']='2024-01-01T01:00:00Z'
    bind()
    check('late-plan',1,plan_path)
    del data['plan_sha256']
    data['rows'][0]['assigned']='2023-12-15'
    r=check('sparse')
    assert r['abstained']==30 and r['immature_or_straddling']==1
    data['rows'][-1]['converted']=None
    r=check('missing')
    assert r['temporal'] is None and r['margin_comparison'] is None
    data['rows'].append(data['rows'][1])
    check('duplicate',1)
print('Strategy holdout, abstention, unknown and duplicate checks passed')
