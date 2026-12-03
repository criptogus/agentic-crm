#!/usr/bin/env python3
"""Exercise the actual JSON CLI and stdio MCP binary in a synthetic workspace."""
import json,subprocess,sys,selectors,time,os,hashlib,pathlib
binary,workspace=sys.argv[1:]
def cli(tool,args):
 r=subprocess.run([binary,'call','--workspace',workspace,'--tool',tool],input=json.dumps(args),text=True,capture_output=True,timeout=20)
 assert r.returncode==0,(tool,r.stderr)
 value=json.loads(r.stdout);assert value['ok'],value
 return value['data']
cap=cli('crm_capabilities',{});assert cap['primary_client']=='ai_agent' and not cap['outbound_execution']
entity=cli('crm_create_entity',{'kind':'person','name':'Alex Example'})
deal=cli('crm_save_opportunity',{'title':'Headless pilot','entity_id':entity['id'],'stage':'lead','currency':'USD'})
draft=cli('crm_create_draft',{'deal_id':deal['id'],'recipient':'alex@example.test','body':'Synthetic scope prepared.'})
assert draft['status']=='draft'
# A policy is auto-loaded by both transports; subprocesses prove replay survives restart.
token='synthetic-smoke-token'
pathlib.Path(workspace,'policy.json').write_text(json.dumps({'principals':[{'id':'smoke-agent','token_sha256':hashlib.sha256(token.encode()).hexdigest(),'scopes':{'brain:read':'allow','opportunities:write':'allow','audit:read':'allow','tasks:read':'allow','tasks:write':'allow','jobs:write':'allow','jobs:work':'allow','drafts:write':'allow'}}]}))
os.environ['CRM_AGENT_TOKEN']=token
command={'key':'smoke-intent','operation':'save_opportunity','opportunity':{'title':'Retry pilot','stage':'lead','currency':'USD'}}
first=cli('crm_execute_command',command);again=cli('crm_execute_command',command)
assert not first['replayed'] and again['replayed'] and first['value']==again['value']
events=cli('crm_list_events',{});assert events[-1]['actor']=='smoke-agent'
denied=subprocess.run([binary,'call','--workspace',workspace,'--tool','crm_create_entity'],input='{"kind":"person","name":"Denied"}',text=True,capture_output=True,timeout=20)
assert denied.returncode!=0 and json.loads(denied.stdout)['error']['code']=='forbidden'
env=os.environ.copy();env.pop('CRM_AGENT_TOKEN')
missing=subprocess.run([binary,'call','--workspace',workspace,'--tool','crm_capabilities'],input='{}',text=True,capture_output=True,timeout=20,env=env)
assert missing.returncode!=0 and 'agent token required' in missing.stderr
p=subprocess.Popen([binary,'mcp','--workspace',workspace],stdin=subprocess.PIPE,stdout=subprocess.PIPE,stderr=subprocess.PIPE,text=True,bufsize=1)
sel=selectors.DefaultSelector();sel.register(p.stdout,selectors.EVENT_READ)
def send(value):
 p.stdin.write(json.dumps(value)+'\n');p.stdin.flush()
def request(i,method,params):
 send({'jsonrpc':'2.0','id':i,'method':method,'params':params})
 deadline=time.monotonic()+15
 while time.monotonic()<deadline:
  assert sel.select(max(0,deadline-time.monotonic())),'MCP response timeout'
  line=p.stdout.readline();assert line,'MCP process exited'
  response=json.loads(line)
  if response.get('id')==i:
   assert 'error' not in response,response
   return response['result']
 raise AssertionError('MCP response timeout')
try:
 request(1,'initialize',{'protocolVersion':'2025-11-25','capabilities':{},'clientInfo':{'name':'agent-smoke','version':'1'}})
 send({'jsonrpc':'2.0','method':'notifications/initialized'})
 tools=request(2,'tools/list',{})['tools'];assert len(tools)==len(cap['tools'])==35
 result=request(3,'tools/call',{'name':'crm_search','arguments':{'query':'Alex','limit':1}})
 assert result['structuredContent']['ok'] and result['structuredContent']['data']['total']==1
 result=request(4,'tools/call',{'name':'crm_search','arguments':{'limit':101}})
 assert result['isError'] and result['structuredContent']['error']['code']=='invalid_input'
 result=request(5,'tools/call',{'name':'crm_execute_command','arguments':command})
 assert result['structuredContent']['data']['replayed']
 result=request(6,'tools/call',{'name':'crm_create_entity','arguments':{'kind':'person','name':'Denied'}})
 assert result['isError'] and result['structuredContent']['error']['code']=='forbidden'
 def command(i,key,op,field,payload):
  response=request(i,'tools/call',{'name':'crm_execute_command','arguments':{'key':key,'operation':op,field:payload}})
  assert not response.get('isError'),response
  return response['structuredContent']['data']['value']
 task=command(7,'mcp-task','save_task','task',{'title':'MCP task','owner':'smoke-agent','state':'open'})
 job=command(8,'mcp-job','schedule_job','schedule',{'task':{'provider':'native-tasks','id':task['id'],'revision':task['revision']},'due':'2026-01-01T00:00:00Z','max_attempts':2,'draft':{'deal_id':deal['id'],'recipient':'robot@example.test','body':'MCP scheduled draft'}})
 lease=command(9,'mcp-claim','claim_job','claim',{'lease_seconds':30})['job']
 assert lease['id']==job['id']
 done=command(10,'mcp-finish','finish_job','finish',{'id':job['id'],'token':lease['lease_token']})
 assert done['state']=='succeeded' and done['draft_id']
 print(json.dumps({'scheduler_mcp':'passed','scoped_replay' :'passed','cli_journey':'passed','stdio_mcp':'passed','tool_count':len(tools)}))
finally:
 sel.close();p.stdin.close()
 try:p.wait(timeout=5)
 except subprocess.TimeoutExpired:p.terminate();p.wait(timeout=5)
