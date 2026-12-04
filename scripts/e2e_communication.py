#!/usr/bin/env python3
"""Synthetic CLI/HTTP communication budget journey; byte counts, not model tokens."""
import json, pathlib, socket, subprocess, sys, tempfile, time, urllib.request, urllib.error
binary = str(pathlib.Path(sys.argv[1]).resolve())
with tempfile.TemporaryDirectory(prefix='crm-communication-') as tmp:
    subprocess.run([binary, 'init', '--workspace', tmp], check=True, capture_output=True)
    def cli(tool, args, ok=True):
        p = subprocess.run([binary, 'call', '--workspace', tmp, '--tool', tool], input=json.dumps(args), text=True, capture_output=True, timeout=20)
        r = json.loads(p.stdout)
        assert r['ok'] == ok and (p.returncode == 0) == ok, (r, p.stderr)
        assert len(p.stdout.splitlines()) == 1, 'machine output must be compact'
        return r
    full = cli('crm_status', {'section':'all'})
    short = cli('crm_status', {})
    size = lambda v: len(json.dumps(v, separators=(',',':'), ensure_ascii=False).encode())
    assert size(short) < size(full)/2
    note = pathlib.Path(tmp, 'brain', 'people', 'large.md')
    config = json.loads(pathlib.Path(tmp, 'config.json').read_text())
    root = pathlib.Path(config['root'])
    if not root.is_absolute(): root = pathlib.Path(tmp) / root
    note = root / 'people' / 'large.md'
    note.parent.mkdir(parents=True, exist_ok=True)
    note.write_text('---\nid: large\ntype: person\ntitle: Large\n---\n' + '界'*7000)
    args = {'id':'native:large'}
    assert cli('crm_get_entity', args, False)['error']['code'] == 'response_too_large'
    focused = dict(args, output={'fields':['entity.id','entity.name']})
    r = cli('crm_get_entity', focused)
    assert r['data']['entity'] == {'id':'native:large','name':'Large'}
    assert cli('crm_get_entity', dict(args, output={'max_bytes':32768}))['data']['entity']['content'].count('界') == 7000
    invalid = {'key':'no-write','entity':{'kind':'person','name':'Never Created'},'output':{'max_bytes':512}}
    assert cli('crm_save_entity', invalid, False)['error']['code'] == 'invalid_input'
    assert cli('crm_search', {'query':'Never Created'})['data']['total'] == 0
    sock=socket.socket(); sock.bind(('127.0.0.1',0)); port=sock.getsockname()[1]; sock.close()
    proc=subprocess.Popen([binary,'serve','--workspace',tmp,'--port',str(port)], stdout=subprocess.DEVNULL, stderr=subprocess.PIPE)
    def http(args):
        req=urllib.request.Request(f'http://127.0.0.1:{port}/api/tools/crm_get_entity',json.dumps(args).encode(),{'Content-Type':'application/json'})
        try:
            with urllib.request.urlopen(req,timeout=2) as response: return json.load(response)
        except urllib.error.HTTPError as error: return json.load(error)
    try:
        deadline=time.monotonic()+10
        while True:
            try: r=http(focused); break
            except urllib.error.URLError:
                assert time.monotonic()<deadline; time.sleep(.05)
        assert r['ok'] and r['data']['entity']['id']=='native:large',r
        r=http(args)
        assert not r['ok'] and r['error']['code']=='response_too_large',r
    finally:
        proc.terminate(); proc.wait(timeout=5)
    print(json.dumps({'status_all_bytes':size(full),'status_session_bytes':size(short),'status_saved_percent':round(100*(1-size(short)/size(full)),1)}))
