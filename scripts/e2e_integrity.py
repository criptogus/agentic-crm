#!/usr/bin/env python3
"""Real CLI/MCP regression for partial writes, CLI discovery and scoped schemas."""
import json, pathlib, selectors, subprocess, sys, tempfile, time
binary=str(pathlib.Path(sys.argv[1]).resolve()); checks=[]
with tempfile.TemporaryDirectory(prefix='crm-integrity-') as tmp:
 root=pathlib.Path(tmp); ws=root/'ws'
 for arg in ['--help','-h','help','version','--version']:
  p=subprocess.run([binary,arg],cwd=root,capture_output=True,text=True);assert p.returncode==0 and p.stdout.strip(),(arg,p.stderr)
 assert not (root/'data').exists()
 checks.append('Help/version succeed outside workspace without creating storage')
 subprocess.run([binary,'setup','--workspace',str(ws),'--profile','agent-full','--agents','sales:sales'],check=True,capture_output=True)
 token=ws/'tokens/sales.token'
 def call(args,ok=True,tool='crm_save_opportunity'):
  p=subprocess.run([binary,'call','--workspace',str(ws),'--token-file',str(token),'--tool',tool],input=json.dumps(args),text=True,capture_output=True)
  assert p.stdout,(p.stderr,args)
  r=json.loads(p.stdout);assert r['ok']==ok,r;return r['data'] if ok else r['error']
 d=call({'key':'new','opportunity':{'title':'Synthetic deal','stage':'lead','currency':'USD','amount_minor':900,'next_action':'Keep this next step','due':'2030-01-02','external_ref':'fixture:1','close_date':'2030-02-01'}})['value']
 patch={'op':'patch','key':'patch','target':{'id':d['id'],'version':d['version']},'changes':{'stage':'qualified'}}
 changed=call(patch)['value']
 for field in ['amount_minor','next_action','due','owner','external_ref','close_date']:assert changed[field]==d[field],(field,changed)
 assert call(patch)['replayed']
 assert call({**patch,'changes':{'stage':'proposal'}},False)['code']=='idempotency_conflict'
 assert call({**patch,'key':'stale'},False)['code']=='conflict'
 call({**patch,'key':'empty','changes':{}},False)
 call({**patch,'key':'null','changes':{'next_action':None}},False)
 checks.append('Patch preserves omitted fields; stable retry, changed intent, stale version, null and empty changes rejected')
 p=subprocess.Popen([binary,'mcp','--workspace',str(ws),'--token-file',str(token)],stdin=subprocess.PIPE,stdout=subprocess.PIPE,stderr=subprocess.PIPE,text=True)
 sel=selectors.DefaultSelector();sel.register(p.stdout,selectors.EVENT_READ)
 def rpc(i,method,params):
  p.stdin.write(json.dumps({'jsonrpc':'2.0','id':i,'method':method,'params':params})+'\n');p.stdin.flush()
  deadline=time.monotonic()+15
  while time.monotonic()<deadline:
   assert sel.select(max(0,deadline-time.monotonic())),'MCP timeout'
   r=json.loads(p.stdout.readline())
   if r.get('id')==i:assert 'error' not in r,r;return r['result']
  raise AssertionError('MCP timeout')
 try:
  rpc(1,'initialize',{'protocolVersion':'2025-11-25','capabilities':{},'clientInfo':{'name':'integrity-fixture','version':'1'}})
  p.stdin.write('{"jsonrpc":"2.0","method":"notifications/initialized"}\n');p.stdin.flush()
  tools=rpc(2,'tools/list',{})['tools'];assert not any('outputSchema' in t for t in tools)
  assert 'crm_backups' not in {t['name'] for t in tools}
  large={'op':'patch','key':'large-mcp','target':{'id':d['id'],'version':changed['version']},'changes':{'amount_minor':9007199254740993}}
  result=rpc(30,'tools/call',{'name':'crm_save_opportunity','arguments':large});assert result.get('structuredContent',{}).get('ok'),result
  changed=result['structuredContent']['data']['value'];assert changed['amount_minor']==9007199254740993,changed
  clear={'op':'patch','key':'clear','target':{'id':d['id'],'version':changed['version']},'changes':{'next_action':'','amount_minor':0}}
  result=rpc(3,'tools/call',{'name':'crm_save_opportunity','arguments':clear});assert result.get('structuredContent',{}).get('ok'),result
  value=result['structuredContent']['data']['value'];assert value.get('amount_minor',0)==0 and not value.get('next_action') and value['external_ref']=='fixture:1'
  # Both discovery and execution remain scoped.
  denied=rpc(4,'tools/call',{'name':'crm_actions','arguments':{'op':'approve','key':'denied','approve':{'action_id':'missing','decision':'approve'}}});assert denied.get('isError'),denied
  checks.append('MCP patch clears explicitly, preserves external reference, omits unavailable backups and repetitive output schemas')
  size=len(json.dumps({'tools':tools},separators=(',',':')).encode())
 finally:
  p.terminate();p.wait(timeout=5);sel.close()
 print(json.dumps({'passed':len(checks),'checks':checks,'sales_tools':len(tools),'sales_tools_list_bytes':size}))
