#!/usr/bin/env python3
"""Real CLI coverage isolation and owner diagnostics; synthetic data only."""
import json, pathlib, subprocess, sys, tempfile
binary=str(pathlib.Path(sys.argv[1]).resolve())
with tempfile.TemporaryDirectory(prefix='crm-coverage-') as tmp:
 ws=pathlib.Path(tmp)/'crm'
 subprocess.run([binary,'setup','--workspace',str(ws),'--agents','viewer:sdr:alice:red:own,other:sdr:bob:blue:own,leads:lead_gen','--no-worker'],check=True,capture_output=True,timeout=120)
 def call(agent,tool,payload):
  p=subprocess.run([binary,'call','--workspace',str(ws),'--token-file',str(ws/'tokens'/f'{agent}.token'),'--tool',tool],input=json.dumps(payload),text=True,capture_output=True,timeout=30)
  r=json.loads(p.stdout); assert r['ok'],r
  return r['data']
 for agent in ['viewer','other']:
  call(agent,'crm_save_opportunity',{'key':agent,'opportunity':{'title':'Synthetic '+agent,'stage':'lead','currency':'BRL'}})
 call('leads','crm_save_entity',{'key':'visible','entity':{'kind':'person','name':'Synthetic Visible'}})
 def report(): return call('viewer','crm_status',{'section':'coverage'})
 before=report()
 assert before['opportunities']==1 and before['visible_to_you']==1,before
 cfg=json.loads((ws/'config.json').read_text())
 brain=pathlib.Path(cfg['root']); brain=brain if brain.is_absolute() else ws/brain
 (brain/'people'/'hidden-fixture.md').write_text('---\ntype: person\ntitle: Synthetic Secret\nid: hidden-fixture\nconfidentiality: confidential\n---\nSynthetic fixture\n')
 (brain/'people'/'plain-fixture.md').write_text('Synthetic note without frontmatter\n')
 (brain/'people'/'meeting-fixture.md').write_text('---\ntype: meeting\ntitle: Synthetic Meeting\n---\nSynthetic fixture\n')
 assert report()==before
 assert not any(key in before for key in ['folders','markdown_notes','loaded_confidential','not_loaded','agents_with_confidential_access'])
 session=call('viewer','crm_status',{})
 assert session['coverage_notice']['verification']=='not_checked'
 p=subprocess.run([binary,'doctor','--workspace',str(ws)],capture_output=True,text=True,timeout=30)
 owner=json.loads(p.stdout)['coverage']
 assert owner['loaded']==2 and owner['loaded_confidential']==1 and owner['opportunities']==2,owner
 assert owner['markdown_notes']==4 and owner['not_loaded']==2,owner
 people=next(f for f in owner['folders'] if f['kind']=='person')
 assert people['skipped_no_frontmatter']==1 and people['skipped_other_type']==1,people
 assert owner['migration_verification']=='unknown' and owner['verification_scope']=='mapped_folders_only'
print('coverage CLI: hidden data invariance, own opportunities, owner totals and unknown migration PASS')
