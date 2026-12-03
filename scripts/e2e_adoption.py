#!/usr/bin/env python3
"""Real binary import, shadow and source identity regressions."""
import json,pathlib,subprocess,sys,tempfile
binary=str(pathlib.Path(sys.argv[1]).resolve());checks=[]
with tempfile.TemporaryDirectory(prefix='crm-adoption-') as tmp:
    root=pathlib.Path(tmp);ws=root/'ws';src=root/'source.csv';planfile=root/'plan.json'
    def run(*args,data=None,ok=True):
        p=subprocess.run([binary,*args],input=json.dumps(data) if data is not None else None,text=True,capture_output=True,timeout=20)
        assert (p.returncode==0)==ok,(p.args,p.stdout,p.stderr)
        return json.loads(p.stdout) if p.stdout.strip() else None
    run('init','--workspace',str(ws))
    cfgpath=ws/'config.json';cfg=json.loads(cfgpath.read_text());cfg['schema']={'pipelines':[{'id':'default','name':'Default','stages':[{'id':'lead','name':'Lead','category':'open'},{'id':'won','name':'Won','category':'won'}]}],'fields':[{'key':'segment','type':'text','label':'Segment'}]};cfgpath.write_text(json.dumps(cfg))
    plan={'source':{'kind':'csv','path':str(src),'id_column':'id'},'pipeline':'default','title_field':'title','stage_field':'stage','stage_map':{'lead':'lead'},'default_currency':'USD','fields':{'segment':'segment'}};planfile.write_text(json.dumps(plan))
    def source(title='A',segment='first'):src.write_text('id,title,stage,segment\n1,'+title+',lead,'+segment+'\n')
    def imp(apply=True):return run('import','--workspace',str(ws),'--plan',str(planfile),*(['--apply'] if apply else []))
    def cli(tool,args):return run('call','--workspace',str(ws),'--tool',tool,data=args)['data']
    source();assert imp(False)['create']==1;assert cli('crm_list_opportunities',{})['total']==0;assert imp()['create']==1
    d=cli('crm_list_opportunities',{})['items'][0];d['amount_minor']=12345
    cli('crm_save_opportunity',{'key':'local-amount','opportunity':d})
    source(segment='second');assert imp()['update']==1
    d=cli('crm_list_opportunities',{})['items'][0];assert d['fields']['segment']=='second' and d['amount_minor']==12345,d
    source('B','second');assert imp()['update']==1
    source('A','first');assert imp()['update']==1;assert imp()['unchanged']==1
    checks.append('dry run, field updates, unmapped amounts and A-B-A retries')
    other=root/'other.csv';other.write_text(src.read_text());plan['source']['path']=str(other);planfile.write_text(json.dumps(plan));assert imp()['create']==1
    assert cli('crm_list_opportunities',{})['total']==2
    other.write_text('id,title,stage,segment\n')
    sh=run('shadow-report','--workspace',str(ws),'--plan',str(planfile));assert sh['divergent']==1,sh
    run('import','--workspace',str(ws),'--plan',str(planfile),'--apply',ok=False)
    checks.append('source isolation and empty-source divergence')
    note=ws/'brain'/'people'/'invalid.md';note.write_text('---\ntype: person\ntitle: Invalid ID\nid: null\n---\nbody\n');before=note.read_bytes()
    run('assign-ids','--workspace',str(ws),'--apply',ok=False);assert note.read_bytes()==before
    checks.append('invalid existing ID rejected without corrupting source')
assert checks
print(json.dumps({'passed':len(checks),'checks':checks}))
