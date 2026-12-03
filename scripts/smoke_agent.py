#!/usr/bin/env python3
"""Exercise the actual JSON CLI and stdio MCP binary in a synthetic workspace."""
import json,subprocess,sys,selectors,time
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
 tools=request(2,'tools/list',{})['tools'];assert len(tools)==8
 result=request(3,'tools/call',{'name':'crm_search','arguments':{'query':'Alex','limit':1}})
 assert result['structuredContent']['ok'] and result['structuredContent']['data']['total']==1
 result=request(4,'tools/call',{'name':'crm_search','arguments':{'limit':101}})
 assert result['isError'] and result['structuredContent']['error']['code']=='invalid_input'
 print(json.dumps({'cli_journey':'passed','stdio_mcp':'passed','tool_count':len(tools)}))
finally:
 sel.close();p.stdin.close()
 try:p.wait(timeout=5)
 except subprocess.TimeoutExpired:p.terminate();p.wait(timeout=5)
