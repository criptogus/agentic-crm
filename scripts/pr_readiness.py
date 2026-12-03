#!/usr/bin/env python3
"""Snapshot exact PR heads and CI for a review batch; never merges or approves."""
import argparse,json,pathlib,subprocess,sys
p=argparse.ArgumentParser();p.add_argument('--repo',required=True);p.add_argument('--pr',type=int,action='append');p.add_argument('--output',default='artifacts/pr-readiness.json');a=p.parse_args()
def gh(*args):
    r=subprocess.run(['gh',*args],text=True,capture_output=True,timeout=60)
    if r.returncode:raise RuntimeError(r.stderr.strip())
    return json.loads(r.stdout)
try:
    numbers=a.pr or [x['number'] for x in gh('pr','list','--repo',a.repo,'--state','open','--limit','100','--json','number')]
    if not numbers:raise RuntimeError('No PRs selected; empty review is not success')
    rows=[]
    for n in sorted(set(numbers)):
        v=gh('pr','view',str(n),'--repo',a.repo,'--json','number,url,title,state,headRefOid,headRefName,baseRefName,statusCheckRollup')
        checks=v.pop('statusCheckRollup'); passed=bool(checks) and all(c.get('conclusion')=='SUCCESS' or c.get('state')=='SUCCESS' for c in checks)
        v.update(ci_passed=passed,checks=checks);rows.append(v)
    report={'repo':a.repo,'prs':rows,'all_ci_passed':all(r['ci_passed'] for r in rows),'note':'CI snapshot only. Not evidence of code review, E2E coverage or merge approval.'}
    out=pathlib.Path(a.output);out.parent.mkdir(parents=True,exist_ok=True);out.write_text(json.dumps(report,indent=2)+'\n')
    print(json.dumps({'prs':len(rows),'all_ci_passed':report['all_ci_passed'],'report':str(out)}))
    sys.exit(0 if report['all_ci_passed'] else 1)
except (RuntimeError,ValueError,subprocess.TimeoutExpired) as e:
    print(str(e),file=sys.stderr);sys.exit(2)
