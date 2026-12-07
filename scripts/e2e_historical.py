#!/usr/bin/env python3
"""Historical record-only and omitted amounts through actual CLI, HTTP and MCP."""
import concurrent.futures, datetime, hashlib, json, os, pathlib, selectors, socket, sqlite3, subprocess, sys, tempfile, time
binary=str(pathlib.Path(sys.argv[1]).resolve());checks=[]
with tempfile.TemporaryDirectory(prefix='crm-historical-') as tmp:
 root=pathlib.Path(tmp);ws=root/'workspace'
 subprocess.run([binary,'init','--workspace',str(ws)],check=True,capture_output=True)
 principals=[]
 for who,team,vis in [('alice','a','team'),('bob','b','team'),('manager','','all')]:
  token='synthetic-history-'+who;(root/(who+'.token')).write_text(token);(root/(who+'.token')).chmod(0o600)
  scopes={s:'allow' for s in ['opportunities:read','opportunities:write','actions:plan','actions:read','health:read']}
  if who=='manager':scopes.update({'opportunities:manage':'allow','actions:dispatch':'allow'})
  principals.append({'id':who,'person':who,'team':team,'visibility':vis,'token_sha256':hashlib.sha256(token.encode()).hexdigest(),'scopes':scopes})
 policy={'principals':principals};(ws/'policy.json').write_text(json.dumps(policy))
 def raw(tool,args,actor='alice',remote=None):
  flags=['--remote',remote] if remote else ['--workspace',str(ws)]
  p=subprocess.run([binary,'call',*flags,'--token-file',str(root/(actor+'.token')),'--tool',tool],input=json.dumps(args),text=True,capture_output=True,timeout=30)
  return json.loads(p.stdout)
 def call(tool,args,actor='alice',error=None,remote=None):
  r=raw(tool,args,actor,remote);assert r['ok']==(error is None),r
  if error:assert r['error']['code']==error,r;return r['error']
  return r['data']
 deal=call('crm_save_opportunity',{'key':'create','opportunity':{'title':'Synthetic opportunity','stage':'lead','currency':'USD','amount_minor':500}})['value']
 update={k:deal[k] for k in ['id','version','title','stage','currency','owner']}
 kept=call('crm_save_opportunity',{'key':'omit','opportunity':update})['value'];assert kept['amount_minor']==500
 call('crm_save_opportunity',{'key':'omit','opportunity':{**update,'amount_minor':0}},error='idempotency_conflict')
 zero={**update,'version':kept['version'],'amount_minor':0}
 cleared=call('crm_save_opportunity',{'key':'clear','opportunity':zero})['value'];assert cleared.get('amount_minor',0)==0
 assert call('crm_save_opportunity',{'key':'clear','opportunity':zero})['replayed']
 call('crm_save_opportunity',{'key':'null','opportunity':{**zero,'amount_minor':None}},error='invalid_input')
 for field,value in [('AMOUNT_MINOR',0),('Amount_minor',None)]:
  call('crm_save_opportunity',{'key':'case-'+field,'opportunity':{**update,field:value}},error='invalid_input')
 checks.append('CLI omission preserves amount; explicit zero clears; null and changed-key intent rejected')
 # Real importer must retain native Go zero semantics, not inherit JSON omission.
 source=root/'deals.csv';source.write_text('id,title,stage,amount\nfixture,Imported example,lead,30\n')
 plan={'source':{'kind':'csv','path':str(source),'namespace':'synthetic-import','id_column':'id'},'title_field':'title','stage_field':'stage','stage_map':{'lead':'lead'},'amount_field':'amount','default_currency':'USD'}
 pp=root/'plan.json';pp.write_text(json.dumps(plan))
 def imp():
  p=subprocess.run([binary,'import','--workspace',str(ws),'--plan',str(pp),'--apply'],capture_output=True,text=True,check=True);r=json.loads(p.stdout);assert r['failed']==0;return r
 assert imp()['create']==1
 source.write_text(source.read_text().replace(',30\n',',0\n'));assert imp()['update']==1;assert imp()['unchanged']==1
 p=subprocess.run([binary,'shadow-report','--workspace',str(ws),'--plan',str(pp)],capture_output=True,text=True,check=True);assert json.loads(p.stdout)['divergent']==0
 checks.append('CSV nonzero-to-zero update and idempotent shadow reconciliation')
 hist={'external_ref':'fixture:history-1','opportunity_id':deal['id'],'channel':'email','recipient':'history@example.test','body':'Already attempted externally','occurred_at':'2020-01-01T00:00:00Z','outcome':'unknown','detail':'Provider timeout'}
 payload={'op':'record_historical','key':'history','historical':hist}
 hidden=call('crm_save_opportunity',{'key':'bob','opportunity':{'title':'Other team','stage':'lead','currency':'USD'}},'bob')['value']
 call('crm_actions',{**payload,'key':'hidden','historical':{**hist,'opportunity_id':hidden['id']}},error='not_found')
 history=call('crm_actions',payload)['value'];assert history['historical'] and not history['attempts'][0].get('token_hash')
 assert 'dispatch_token' not in history and 'send_authorized' not in history
 assert call('crm_actions',payload)['replayed']
 call('crm_actions',{**payload,'key':'duplicate'},error='operation_failed')
 call('crm_actions',{'op':'dispatch','key':'send-historical','dispatch':{'action_id':history['id'],'payload_hash':history['payload_hash']}},'manager',error='already_dispatched')
 call('crm_actions',{'op':'outcome','key':'known-token','outcome':{'action_id':history['id'],'dispatch_token':'historical-record-only','outcome':'delivered','receipt_ref':'fake'}},'manager',error='operation_failed')
 for name,patch in [('future',{'occurred_at':'2199-01-01T00:00:00Z'}),('no-detail',{'detail':''}),('no-receipt',{'outcome':'delivered','receipt_ref':''}),('fake-experiment',{'tags':{'experiment_id':'fake','variant':'a'}})]:
  call('crm_actions',{'op':'record_historical','key':name,'historical':{**hist,'external_ref':'fixture:'+name,**patch}},error='operation_failed')
 with concurrent.futures.ThreadPoolExecutor(max_workers=2) as pool:
  results=list(pool.map(lambda i:raw('crm_actions',{'op':'record_historical','key':'concurrent-'+str(i),'historical':{**hist,'external_ref':'fixture:concurrent'}}),range(2)))
 assert sum(r['ok'] for r in results)==1
 principals[0]['scopes']['actions:plan']='deny';(ws/'policy.json').write_text(json.dumps(policy))
 call('crm_actions',payload,error='forbidden')
 principals[0]['scopes']['actions:plan']='allow';(ws/'policy.json').write_text(json.dumps(policy))
 checks.append('Historical record-only, no known token, unique source reference, cross-team and input denials')
 sock=socket.socket();sock.bind(('127.0.0.1',0));port=sock.getsockname()[1];sock.close();url=f'http://127.0.0.1:{port}'
 server=subprocess.Popen([binary,'serve','--workspace',str(ws),'--port',str(port)],stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL)
 try:
  deadline=time.monotonic()+10
  while True:
   try:
    with socket.create_connection(('127.0.0.1',port),timeout=.2):break
   except OSError:
    assert time.monotonic()<deadline;time.sleep(.05)
  reconcile={'action_id':history['id'],'expected_updated_at':history['updated_at'],'outcome':'failed','receipt_ref':'provider:verified-absence','detail':'Provider confirms no delivery'}
  rec={'op':'reconcile_historical','key':'reconcile','historical_outcome':reconcile}
  call('crm_actions',rec,'bob',error='not_found',remote=url)
  call('crm_actions',{**rec,'historical_outcome':{**reconcile,'expected_updated_at':'stale'}},error='conflict',remote=url)
  resolved=call('crm_actions',rec,remote=url)['value'];assert resolved['state']=='failed' and len(resolved['attempts'])==1 and len(resolved['historical_outcome_history'])==1
  assert call('crm_actions',rec,remote=url)['replayed']
  call('crm_actions',{'op':'dispatch','key':'failed-send','dispatch':{'action_id':resolved['id'],'payload_hash':resolved['payload_hash']}},'manager',error='already_dispatched',remote=url)
  # Transfer ownership; both creation/reconciliation cached results must be denied.
  moved={**cleared,'owner':'bob'}
  call('crm_save_opportunity',{'key':'move','opportunity':moved},'manager',remote=url)
  call('crm_actions',payload,error='not_found',remote=url)
  call('crm_actions',rec,error='not_found',remote=url)
  checks.append('HTTP historical reconciliation, stale-version rejection and cached replay denial after handoff')
  proc=subprocess.Popen([binary,'mcp','--remote',url,'--token-file',str(root/'bob.token')],stdin=subprocess.PIPE,stdout=subprocess.PIPE,stderr=subprocess.DEVNULL,text=True)
  try:
   sel=selectors.DefaultSelector();sel.register(proc.stdout,selectors.EVENT_READ)
   for i,method,params in [(1,'initialize',{'protocolVersion':'2024-11-05','capabilities':{},'clientInfo':{'name':'history-fixture','version':'1'}}),(2,'tools/list',{}),(3,'tools/call',{'name':'crm_actions','arguments':{'op':'record_historical','key':'mcp-history','historical':{**hist,'external_ref':'fixture:mcp','outcome':'delivered','receipt_ref':'provider:mcp'}}})]:
    proc.stdin.write(json.dumps({'jsonrpc':'2.0','id':i,'method':method,'params':params})+'\n');proc.stdin.flush();assert sel.select(10);answer=json.loads(proc.stdout.readline());assert 'result' in answer,answer
   assert not answer['result'].get('isError') and 'fixture:mcp' in json.dumps(answer)
  finally:proc.terminate();proc.wait(timeout=5)
  checks.append('Actual MCP discovery and record-only historical creation after ownership transfer')
 finally:server.terminate();server.wait(timeout=5)
print(json.dumps({'passed':len(checks),'checks':checks}))
