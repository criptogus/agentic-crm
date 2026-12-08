#!/usr/bin/env python3
"""Install a published release and run the existing E2E suite without invoking Go."""
import argparse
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
a = p.parse_args()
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
        console = subprocess.run([sys.executable,str(binary.parent/'scripts/e2e_console.py'),str(binary),'--output',str(console_dir)])
        console_code = console.returncode
        report['console_exit_code'] = console_code
        if console_code == 0:
            report['console'] = json.loads((console_dir/'report.json').read_text())
    report.update(version=a.version,installed=True,checksum_verified=True,compiled=False,
                  source='https://github.com/criptogus/agentic-crm/releases/tag/'+a.version)
    out.write_text(json.dumps(report,indent=2))
    print(json.dumps({k:report[k] for k in ('version','installed','checksum_verified','compiled','passed','failed')}))
    sys.exit(result.returncode or console_code)
