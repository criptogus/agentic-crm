#!/usr/bin/env python3
"""One-command verification. Temporary workspaces only; no real brain writes."""
import argparse,json,subprocess,tempfile,time,pathlib,sys,os
p=argparse.ArgumentParser();p.add_argument('--output',default='artifacts/verify.json');p.add_argument('--binary',help='Verify an existing release binary without compiling; Go tests, repository-only lint and cross-build are excluded');a=p.parse_args()
root=pathlib.Path(__file__).resolve().parents[1];results=[]
def run(name,args,expected_failure=False):
 start=time.monotonic();r=subprocess.run(args,cwd=root,text=True,capture_output=True)
 code=(0 if r.returncode!=0 and 'no entities found' in r.stderr else 1) if expected_failure else r.returncode
 results.append(dict(name=name,exit_code=code,seconds=round(time.monotonic()-start,3),output=(r.stdout+r.stderr)[-12000:]))
 print(f'{name}: {"PASS" if code==0 else "FAIL"}',flush=True)
 return r
# These linters require Git-tracked source files; release archives have neither
# repository metadata nor Go registration sources. They run before packaging.
if not a.binary:
 run('agent-doc-tools-check',[sys.executable,'scripts/agent_doc_tools_check.py'])
run('agent-doc-tools-tests',[sys.executable,'scripts/test_agent_doc_tools_check.py'])
if not a.binary:
 run('personal-paths-check',[sys.executable,'scripts/check_personal_paths.py'])
run('personal-paths-tests',[sys.executable,'scripts/test_personal_paths.py'])
run('text-ablation-e2e',[sys.executable,'scripts/test_text_ablation_eval.py'])
if not a.binary:
 run('unit-and-contract-tests',['go','test','-race','-count=1','./...'])
 run('static-analysis',['go','vet','./...'])
run('pilot-report-empty',[sys.executable,'scripts/test_pilot_report_empty.py'])
run('strategy-review',[sys.executable,'scripts/test_strategy_review.py'])
run('crp-record-checks',[sys.executable,'scripts/test_crp_check.py'])
with tempfile.TemporaryDirectory(prefix='agentic-crm-verify-') as tmp:
 binary=str(pathlib.Path(a.binary).resolve()) if a.binary else str(pathlib.Path(tmp)/'crm')
 build=None if a.binary else run('build',['go','build','-o',binary,'./cmd/crm'])
 if a.binary and (not pathlib.Path(binary).is_file() or not os.access(binary,os.X_OK)):
  p.error('--binary must name an existing executable')
 if a.binary or build.returncode==0:
  run('pilot-report-e2e',[sys.executable,'scripts/e2e_pilot_report.py',binary])
  run('agent-evaluation-e2e',[sys.executable,'scripts/e2e_agent_evaluation.py',binary])
  run('usage-observability-e2e',[sys.executable,'scripts/e2e_usage.py',binary])
  run('coverage-isolation-e2e',[sys.executable,'scripts/e2e_coverage.py',binary])
  run('operations-health-e2e',[sys.executable,'scripts/e2e_operations_health.py',binary])
  run('agent-operations-e2e',[sys.executable,'scripts/e2e_agent_ops.py',binary])
  run('complete-agent-profile-e2e',[sys.executable,'scripts/e2e_agent_profile.py',binary])
  run("brain-bridge-e2e",[sys.executable,"scripts/e2e_brain_bridge.py",binary])
  run('second-brain-mapping',[binary,'doctor','--config','examples/second-brain/config.json'])
  run('alternate-mapping',[binary,'doctor','--config','examples/alternate/config.json'])
  run('hermes-plugin-e2e',[sys.executable,'scripts/e2e_hermes.py',binary])
  run('communication-budget-e2e',[sys.executable,'scripts/e2e_communication.py',binary])
  run('identity-fields-cli-e2e',[sys.executable,'scripts/e2e_identity_fields.py',binary])
  run('native-initialization',[binary,'init','--workspace',tmp+'/native'])
  run('native-empty-is-not-success',[binary,'doctor','--workspace',tmp+'/native'],expected_failure=True)
  run('headless-cli-and-stdio-mcp',[sys.executable,'scripts/smoke_agent.py',binary,tmp+'/native'])
  run('scheduler-http-cli-e2e',[sys.executable,'scripts/e2e_scheduler.py',binary])
  run('intelligence-bootstrap-worker-e2e',[sys.executable,'scripts/e2e_intelligence.py',binary])
  run('schema-realtime-protocol-e2e',[sys.executable,'scripts/e2e_schema.py',binary])
  run('encrypted-backups-e2e',[sys.executable,'scripts/e2e_backups.py',binary])
  run('people-teams-visibility-e2e',[sys.executable,'scripts/e2e_visibility.py',binary])
  run('integration-verification-e2e',[sys.executable,'scripts/e2e_integration.py',binary])
  run('adoption-import-e2e',[sys.executable,'scripts/e2e_adoption.py',binary])
  run('privacy-isolation-e2e',[sys.executable,'scripts/e2e_privacy.py',binary])
  run('integrity-cli-mcp-e2e',[sys.executable,'scripts/e2e_integrity.py',binary])
  run('historical-record-only-e2e',[sys.executable,'scripts/e2e_historical.py',binary])
  run('multi-agent-follow-through-e2e',[sys.executable,'scripts/e2e_followthrough.py',binary])
  run('growth-security-e2e',[sys.executable,'scripts/e2e_growth.py',binary])
  run('outbound-learning-security-e2e',[sys.executable,'scripts/e2e_outbound.py',binary])
  run('revenue-marketing-security-e2e',[sys.executable,'scripts/e2e_revenue_marketing.py',binary])
  run('sales-loop-e2e',[sys.executable,'scripts/e2e_sales_loop.py',binary])
  run('installer-e2e',[sys.executable,'scripts/e2e_install.py',binary])
  run('accounts-duplicates-e2e',[sys.executable,'scripts/e2e_accounts.py',binary])
  run('followup-triage-panel-e2e',[sys.executable,'scripts/e2e_followup_triage_panel.py',binary])
  if sys.platform=='darwin' and not a.binary:
   env=os.environ.copy();env.update(GOOS='linux',GOARCH='amd64',CGO_ENABLED='0')
   start=time.monotonic();r=subprocess.run(['go','build','-o',tmp+'/crm-linux','./cmd/crm'],cwd=root,env=env,capture_output=True,text=True)
   results.append(dict(name='linux-amd64-build',exit_code=r.returncode,seconds=round(time.monotonic()-start,3),output=r.stderr[-4000:]))
report={'passed':sum(x['exit_code']==0 for x in results),'failed':sum(x['exit_code']!=0 for x in results),'checks':results}
out=pathlib.Path(a.output);out.parent.mkdir(parents=True,exist_ok=True);out.write_text(json.dumps(report,indent=2))
print(json.dumps({k:v for k,v in report.items() if k!='checks'}))
sys.exit(1 if not results or report['failed'] else 0)
