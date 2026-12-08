#!/usr/bin/env python3
"""Measure actual stdio MCP discovery bytes across isolated role presets (no LLM token estimate)."""
import argparse,json,pathlib,selectors,subprocess,tempfile,time
p=argparse.ArgumentParser();p.add_argument('binary');p.add_argument('--output',required=True);a=p.parse_args();binary=str(pathlib.Path(a.binary).resolve());results=[]
with tempfile.TemporaryDirectory(prefix='crm-mcp-measure-') as tmp:
 ws=pathlib.Path(tmp)/'ws'
 subprocess.run([binary,'setup','--workspace',str(ws),'--profile','agent-full','--agents','lead:lead_gen,sales:sales,manager:crm_manager'],capture_output=True,check=True)
 for actor in ['lead','sales','manager','owner']:
  proc=subprocess.Popen([binary,'mcp','--workspace',str(ws),'--token-file',str(ws/'tokens'/f'{actor}.token')],stdin=subprocess.PIPE,stdout=subprocess.PIPE,stderr=subprocess.PIPE,text=True)
  sel=selectors.DefaultSelector();sel.register(proc.stdout,selectors.EVENT_READ)
  def rpc(i,method,params):
   proc.stdin.write(json.dumps({'jsonrpc':'2.0','id':i,'method':method,'params':params})+'\n');proc.stdin.flush();end=time.monotonic()+15
   while time.monotonic()<end:
    assert sel.select(max(0,end-time.monotonic())),'MCP timeout'
    line=proc.stdout.readline();assert line,'MCP exited';r=json.loads(line)
    if r.get('id')==i:assert 'error' not in r,r;return r['result']
   raise AssertionError('MCP timeout')
  try:
   rpc(1,'initialize',{'protocolVersion':'2025-11-25','capabilities':{},'clientInfo':{'name':'schema-measure','version':'1'}})
   r=rpc(2,'tools/list',{});assert r['tools'];results.append({'actor':actor,'tools':len(r['tools']),'compact_json_bytes':len(json.dumps(r,separators=(',',':'),ensure_ascii=False).encode()),'tool_names':[t['name'] for t in r['tools']]})
  finally:proc.terminate();proc.wait(timeout=5);sel.close()
out=pathlib.Path(a.output);out.parent.mkdir(parents=True,exist_ok=True);out.write_text(json.dumps({'measurements':results,'unit':'UTF-8 compact JSON bytes, not model tokens'},indent=2));print(out.read_text())
