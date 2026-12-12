#!/usr/bin/env python3
"""Install a published release and run the existing E2E suite without invoking Go."""
import argparse
import hashlib
import json
import os
import pathlib
import re
import subprocess
import sys
import tempfile

p = argparse.ArgumentParser()
p.add_argument('--version', required=True)
p.add_argument('--console', action='store_true', help='Also run rendered packaged console E2E (requires Playwright/Chromium)')
p.add_argument('--output', default='artifacts/published-release-verify.json')
p.add_argument('--clients',nargs='+',choices=['claude','codex'],help='Exercise installed clients with disposable profiles')
p.add_argument('--upgrade-from',action='append',nargs=2,metavar=('SCHEMA','BINARY'),default=[],
               help='Verified previous binary and schema for encrypted rehearsal, repeat for multiple releases')
a = p.parse_args()
for schema,old in a.upgrade_from:
    if schema not in ('20','21','22') or not pathlib.Path(old).is_file():
        p.error('expected schema 20, 21 or 22 and an existing trusted binary')
if not re.fullmatch(r'v[0-9]+\.[0-9]+\.[0-9]+(?:-[a-zA-Z0-9.-]+)?', a.version):
    p.error('expected a version such as v0.19.0')
repo = pathlib.Path(__file__).resolve().parents[1]
out = pathlib.Path(a.output).resolve()
out.parent.mkdir(parents=True, exist_ok=True)
with tempfile.TemporaryDirectory(prefix='crm-published-release-') as tmp:
    env = dict(os.environ, CRM_VERSION=a.version, CRM_INSTALL_ONLY='1', CRM_INSTALL_DIR=tmp)
    # Never inherit a test mirror: this command verifies the public GitHub release.
    env.pop('CRM_DOWNLOAD_BASE', None)
    installed = subprocess.run(['sh', str(repo/'scripts/install.sh')], env=env, capture_output=True, text=True, timeout=180)
    if installed.returncode:
        out.write_text(json.dumps({'version':a.version,'installed':False,'error':installed.stderr}))
        sys.stderr.write(installed.stderr)
        sys.exit(1)
    binary = pathlib.Path(tmp)/a.version/'crm'
    result = subprocess.run([sys.executable,str(repo/'scripts/verify.py'),'--binary',str(binary),'--output',str(out)],cwd=repo,env=dict(os.environ,CRM_EXPECTED_RELEASE_VERSION=a.version))
    report = json.loads(out.read_text())
    console_code = 0
    if a.console:
        console_dir = out.parent/(out.stem+'-console')
        console = subprocess.run([sys.executable,str(repo/'scripts/e2e_console.py'),str(binary),'--output',str(console_dir)])
        console_code = console.returncode
        report['console_exit_code'] = console_code
        if console_code == 0:
            report['console'] = json.loads((console_dir/'report.json').read_text())
    failures=[]
    if result.returncode or not report.get('passed') or report.get('failed')!=0:
        failures.append('package')
    if a.console and (console_code or not report['console'].get('passed') or report['console'].get('failed')!=0):
        failures.append('console')

    def capture(label, script, *arguments):
        try:
            proc=subprocess.run([sys.executable,str(repo/'scripts'/script),*arguments],
                                capture_output=True,text=True,timeout=240)
            data=json.loads(proc.stdout)
            if proc.returncode or not isinstance(data,dict) or not data:
                raise ValueError('failed check')
            return data
        except (ValueError,OSError,subprocess.TimeoutExpired):
            failures.append(label)
            return {'failed':True}

    if a.clients:
        report['clients']=capture('clients','verify_runtime_clients.py',binary,*a.clients)
        if set(report['clients'])!=set(a.clients) and 'clients' not in failures:
            failures.append('clients')
    report['upgrades']=[]
    require_index=tuple(map(int,a.version[1:].split('-')[0].split('.'))) >= (0,30,0)
    for i,(schema,old) in enumerate(a.upgrade_from):
        label='upgrade-'+str(i+1)
        evidence=capture(label,'verify_upgrade.py','--old',str(pathlib.Path(old).resolve()),'--new',binary,
                         '--before',schema,'--after','22','--encrypted',*(['--require-offer-index'] if require_index else []))
        if label not in failures and (evidence.get('before')!=int(schema) or evidence.get('after')!=22 or
                not all(evidence.get(k) is True for k in ('upgrade','restore','replay','encrypted_checked'))):
            failures.append(label)
        report['upgrades'].append(dict(source_sha256=hashlib.sha256(pathlib.Path(old).read_bytes()).hexdigest(),
                                       evidence=evidence))
    report['failed_stages']=failures
    report.update(version=a.version,installed=True,checksum_verified=True,compiled=False,
                  source='https://github.com/criptogus/agentic-crm/releases/tag/'+a.version)
    out.write_text(json.dumps(report,indent=2))
    print(json.dumps({k:report[k] for k in ('version','installed','checksum_verified','compiled','passed','failed','failed_stages')}))
    sys.exit(int(bool(failures)))
