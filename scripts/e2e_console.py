#!/usr/bin/env python3
"""Rendered owner console against a real CRM server, with synthetic isolated data.
Requires: python3 -m pip install -r scripts/browser-requirements.txt
          python3 -m playwright install chromium
"""
import argparse, json, pathlib, socket, subprocess, tempfile, time
from playwright.sync_api import sync_playwright, expect
ap=argparse.ArgumentParser();ap.add_argument('binary');ap.add_argument('--output',default='artifacts/console-e2e');args=ap.parse_args()
binary=str(pathlib.Path(args.binary).resolve());out=pathlib.Path(args.output);out.mkdir(parents=True,exist_ok=True);checks=[]
with tempfile.TemporaryDirectory(prefix='crm-console-') as tmp:
 ws=pathlib.Path(tmp)/'workspace'
 subprocess.run([binary,'setup','--workspace',str(ws),'--profile','agent-full','--agents','sales:sales'],check=True,capture_output=True)
 owner=(ws/'tokens/owner.token').read_text().strip()
 def call(tool,data):
  p=subprocess.run([binary,'call','--workspace',str(ws),'--token-file',str(ws/'tokens/sales.token'),'--tool',tool],input=json.dumps(data),capture_output=True,text=True)
  assert p.stdout,p.stderr
  r=json.loads(p.stdout);assert r['ok'],r;return r['data']
 sock=socket.socket();sock.bind(('127.0.0.1',0));port=sock.getsockname()[1];sock.close();url=f'http://127.0.0.1:{port}'
 srv=subprocess.Popen([binary,'serve','--workspace',str(ws),'--port',str(port)],stdout=subprocess.DEVNULL,stderr=subprocess.PIPE)
 try:
  deadline=time.monotonic()+10
  while True:
   try:
    with socket.create_connection(('127.0.0.1',port),timeout=.2):break
   except OSError:
    assert time.monotonic()<deadline;time.sleep(.05)
  with sync_playwright() as pw:
   browser=pw.chromium.launch();page=browser.new_page(viewport={'width':1440,'height':1000});errors=[]
   page.on('pageerror',lambda e:errors.append(str(e)))
   page.goto(url);expect(page.locator('#login')).to_be_visible()
   page.locator('#token').fill('invalid-fixture-key');page.locator('#login-form button').click();expect(page.locator('#login-error')).not_to_be_empty()
   page.locator('#token').fill(owner);page.locator('#login-form button').click();expect(page.locator('#content')).to_contain_text('Nothing is waiting')
   page.screenshot(path=str(out/'empty-desktop.png'),full_page=True)
   checks.append('Rendered login, rejected credential, successful owner login and empty state')
   for i in range(8):
    d=call('crm_save_opportunity',{'key':f'deal-{i}','opportunity':{'title':f'Synthetic account {i}','stage':'lead','currency':'USD','amount_minor':2500,'next_action':'Confirm synthetic scope','due':'2030-02-01'}})['value']
   for i in range(12):
    call('crm_actions',{'op':'plan','key':f'plan-{i}','plan':{'opportunity_id':d['id'],'channel':'email','recipient':f'fixture{i}@example.test','subject':f'Synthetic message {i}','body':'Synthetic long message. '*250,'rationale':'Synthetic console regression'}})
   page.locator('[data-view=pipeline]').click();expect(page.locator('#content')).to_contain_text('Confirm synthetic scope');expect(page.locator('#content')).to_contain_text('2030-02-01');expect(page.locator('#content')).to_contain_text('sales')
   expect(page.locator('#content .card')).to_have_count(5)
   page.locator('#next').click();expect(page.locator('#page-label')).to_have_text('Page 2');expect(page.locator('#content .card')).to_have_count(3)
   page.locator('#previous').click();expect(page.locator('#page-label')).to_have_text('Page 1')
   page.screenshot(path=str(out/'pipeline-desktop.png'),full_page=True)
   checks.append('Pipeline restores next step, due date and owner; bounded next/previous pages')
   page.locator('[data-view=messages]').click();expect(page.locator('#content .card')).to_have_count(5);expect(page.locator('#content')).to_contain_text('Synthetic account 7');expect(page.locator('#error')).to_be_hidden()
   page.locator('#next').click();expect(page.locator('#page-label')).to_have_text('Page 2')
   page.locator('[data-view=approvals]').click();expect(page.locator('#content .card')).to_have_count(5);expect(page.locator('#content')).to_contain_text('Synthetic account 7')
   page.locator('[data-decide=approve]').first.click();expect(page.locator('#notice')).to_contain_text('Approved')
   expect(page.locator('#pending-count')).to_have_text('11')
   checks.append('Large message bodies paginate above old 16KiB limit; exact-payload owner approval succeeds')
   page.locator('[data-view=report]').click();expect(page.locator('#title')).to_have_text('Report.');expect(page.locator('#error')).to_be_hidden()
   # HTTP partial write against real server and its scoped command path.
   token=(ws/'tokens/sales.token').read_text().strip()
   patch={'op':'patch','key':'http-patch','target':{'id':d['id'],'version':d['version']},'changes':{'next_action':'Updated through HTTP'}}
   r=page.request.post(url+'/api/tools/crm_save_opportunity',headers={'Authorization':'Bearer '+token},data=patch).json();assert r['ok'] and r['data']['value']['owner']=='sales',r
   checks.append('HTTP patch retains ownership and owner report renders')
   page.route('**/api/tools/crm_actions', lambda route: (time.sleep(.3), route.continue_()))
   page.locator('[data-view=messages]').click();expect(page.locator('#content')).to_have_attribute('aria-busy','true');expect(page.locator('#content')).to_contain_text('Loading')
   expect(page.locator('#content .card')).to_have_count(5);page.unroute('**/api/tools/crm_actions')
   checks.append('Accessible loading state while actual server request is delayed')
   page.set_viewport_size({'width':390,'height':844});page.locator('[data-view=pipeline]').click();expect(page.locator('#content')).to_contain_text('Updated through HTTP')
   assert page.evaluate('document.documentElement.scrollWidth <= window.innerWidth')
   page.locator('#next').focus();assert page.evaluate('document.activeElement.id')=='next';page.keyboard.press('Enter');expect(page.locator('#page-label')).to_have_text('Page 2')
   page.screenshot(path=str(out/'pipeline-mobile.png'),full_page=True)
   page.route('**/api/tools/**',lambda route:route.abort())
   page.locator('[data-view=messages]').click();expect(page.locator('#error')).to_be_visible();expect(page.locator('#pager')).to_be_hidden();assert page.evaluate('document.activeElement.id')=='error'
   page.screenshot(path=str(out/'error-mobile.png'),full_page=True);page.unroute('**/api/tools/**')
   page.locator('#error button').click();expect(page.locator('#error')).to_be_hidden();expect(page.locator('#content .card')).to_have_count(5)
   checks.append('Mobile no overflow, keyboard pagination, focused network error and recovery')
   assert not errors,errors
   browser.close()
 finally:
  srv.terminate();srv.wait(timeout=5)
report={'passed':len(checks),'failed':0,'checks':checks,'fixture':'synthetic','live_host':False}
(out/'report.json').write_text(json.dumps(report,indent=2));print(json.dumps(report))
