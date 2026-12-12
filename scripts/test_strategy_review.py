"""Exercise the public batch interface against independent synthetic customers."""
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
    def check(label,code=2):
        src,out=root/'data.json',root/label
        src.write_text(json.dumps(data))
        proc=subprocess.run([sys.executable,str(Path(__file__).with_name('strategy_review.py')),'experiment',str(src),str(out)])
        assert proc.returncode==code
        if code==1:
            assert not out.exists()
            return
        assert out.stat().st_mode & 0o777 == 0o600
        return json.loads(out.read_text())
    r=check('complete')
    assert r['temporal']['baseline_brier']==0.25 and r['temporal']['segment_brier']==0
    assert r['margin_comparison']['difference_minor']==100 and not r['automatic_activation']
    data['rows'][0]['assigned']='2023-12-15'
    r=check('sparse')
    assert r['abstained']==30 and r['immature_or_straddling']==1
    data['rows'][-1]['converted']=None
    r=check('missing')
    assert r['temporal'] is None and r['margin_comparison'] is None
    data['rows'].append(data['rows'][1])
    check('duplicate',1)
print('Strategy holdout, abstention, unknown and duplicate checks passed')
