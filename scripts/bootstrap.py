#!/usr/bin/env python3
"""Build an isolated GrokBot workspace, activate its worker, and verify readiness."""
from agent_ids import valid_agent_id

import argparse
import hashlib
import json
import os
import pathlib
import secrets
import subprocess
import sys
import time

parser = argparse.ArgumentParser()
parser.add_argument('--workspace', required=True)
parser.add_argument('--brain-config', help='Existing approved brain configuration; source remains read-only')
parser.add_argument('--native-tasks', action='store_true', help='Explicitly own tasks here when the connected brain has no task system')
parser.add_argument('--binary', help='Use an already-built CRM binary, otherwise build from this checkout')
parser.add_argument('--worker-interval', default='60s', help='Background polling interval, 1s..1h')
parser.add_argument('--agents', default='', help='Extra GrokBot agents as id:role[:person[:team[:visibility]]], e.g. ana_sdr:sdr:Ana:south,bia:sales:Bia:south,ops:crm_manager:Gus. Visibility is own, team or all (defaults by role). An approver and a worker identity are added automatically.')
parser.add_argument('--backup-dir', help='Folder inside the Dropbox, OneDrive or Google Drive sync folder for encrypted backups (option A: the desktop app uploads them)')
parser.add_argument('--backup-recipient', help='Owner age public key (age1...) from `crm backup-keygen` run on another device; if omitted a key pair is generated and its private key must be moved off this machine')
parser.add_argument('--backup-interval-hours', type=int, default=24)
parser.add_argument('--no-worker', action='store_true', help='Install without starting the worker (diagnostics only)')
args = parser.parse_args()
repo = pathlib.Path(__file__).resolve().parents[1]
root = pathlib.Path(args.workspace).expanduser().resolve()
if root.exists() and any(root.iterdir()):
    raise SystemExit('Workspace must be new or empty; existing state is never overwritten.')
connected_config = None
if args.brain_config:
    config_path = pathlib.Path(args.brain_config).expanduser().resolve()
    config = json.loads(config_path.read_text())
    if config.get('mode') != 'markdown':
        raise SystemExit('Connected configuration must use markdown mode. Omit --brain-config for native mode.')
    config['root'] = str((config_path.parent/config['root']).resolve())
    if config.get('tasks', {}).get('mode') == 'json':
        config['tasks']['path'] = str((config_path.parent/config['tasks']['path']).resolve())
    if args.native_tasks:
        if config.get('tasks', {}).get('mode') == 'json':
            raise SystemExit('Cannot replace an external task provider with native tasks.')
        config['tasks'] = {'mode': 'native'}
    if config.get('tasks', {}).get('mode') not in ('native','json'):
        raise SystemExit('Full activation requires the canonical task provider. Configure tasks.mode=json, or explicitly use --native-tasks only if no external task system exists.')

    connected_config = config
ROLES = {'lead_gen','sdr','sales','crm_manager','approver','worker'}
agents = [('grokbot', None)]
org = {}
for pair in [x for x in args.agents.split(',') if x.strip()]:
    parts = pair.strip().split(':')
    if len(parts) < 2 or len(parts) > 5:
        raise SystemExit(f'Invalid agent {pair!r}: use id:role[:person[:team[:visibility]]]')
    agent_id, role = parts[0], parts[1]
    person = parts[2] if len(parts) > 2 else ''
    team = parts[3] if len(parts) > 3 else ''
    visibility = parts[4] if len(parts) > 4 else ''
    if visibility not in ('', 'own', 'team', 'all') or len(person) > 100 or len(team) > 100:
        raise SystemExit(f'Invalid agent {pair!r}: visibility must be own, team or all')
    org[agent_id] = {k: v for k, v in (('person', person), ('team', team), ('visibility', visibility)) if v}
    if not valid_agent_id(agent_id) or role not in ROLES or agent_id in ('grokbot','local-owner','approver','worker') or agent_id in [a for a,_ in agents]:
        raise SystemExit(f'Invalid agent {pair!r}: use id:role with role in {sorted(ROLES)}')
    agents.append((agent_id, role))
agents += [('approver','approver'),('worker','worker')]
root.mkdir(parents=True, exist_ok=True, mode=0o700);root.chmod(0o700)
(root/'bin').mkdir(mode=0o700)
binary = root/'bin/crm'
if args.binary:
    import shutil
    shutil.copy2(pathlib.Path(args.binary).resolve(), binary)
else:
    subprocess.run(['go', 'build', '-trimpath', '-o', str(binary), './cmd/crm'], cwd=repo, check=True)
binary.chmod(0o700)
subprocess.run([str(binary), 'init', '--workspace', str(root)], check=True)
if connected_config is not None:
    (root/'config.json').write_text(json.dumps(connected_config, indent=2))
backup_report = None
if args.backup_dir:
    backup_dir = pathlib.Path(args.backup_dir).expanduser().resolve()
    if backup_dir == root or root in backup_dir.parents or backup_dir in root.parents:
        raise SystemExit('Backup folder must be separate from the workspace; never sync the live workspace.')
    recipient = args.backup_recipient
    key_file = None
    if not recipient:
        key_file = root/'MOVE-THIS-backup-private.key'
        out = subprocess.run([str(binary), 'backup-keygen', '--out', str(key_file)], check=True, capture_output=True, text=True)
        recipient = json.loads(out.stdout)['recipient']
    cfg_path = root/'config.json'
    cfg = json.loads(cfg_path.read_text())
    cfg['backup'] = {'dir': str(backup_dir), 'recipients': [recipient], 'interval_hours': args.backup_interval_hours}
    cfg_path.write_text(json.dumps(cfg, indent=2));cfg_path.chmod(0o600)
    backup_report = {'mode': 'sync_folder', 'dir': str(backup_dir), 'recipient': recipient,
                     'private_key_file': str(key_file) if key_file else 'kept by owner',
                     'owner_action': 'Move the private key file to a password manager or offline storage and delete it here; without it no backup can be restored.' if key_file else 'Keep the private key off this machine.'}
# The original all-scope 'grokbot' identity stays for backwards compatibility.
legacy_scopes = ['brain:read','brain:write','opportunities:read','opportunities:write','drafts:read','drafts:write','audit:read','events:read','tasks:read','tasks:write','jobs:read','jobs:write','jobs:work','intelligence:read','intelligence:write','analytics:read','automation:write','signals:read','health:read','sources:read','sources:write','commitments:read','commitments:write','actions:read','actions:plan','actions:dispatch','backups:read','backups:write','backups:run']
tokens_dir = root/'tokens';tokens_dir.mkdir(mode=0o700)
principals = []
for agent_id, role in agents:
    token = secrets.token_urlsafe(32)
    path = root/'grokbot.token' if agent_id == 'grokbot' else tokens_dir/f'{agent_id}.token'
    path.write_text(token);path.chmod(0o600)
    principal = {'id':agent_id,'token_sha256':hashlib.sha256(token.encode()).hexdigest(),'scopes':{}}
    if role: principal['role'] = role
    else: principal['scopes'] = {scope:'allow' for scope in legacy_scopes}
    principal.update(org.get(agent_id, {}))
    principals.append(principal)
policy = {'principals':principals}
(root/'policy.json').write_text(json.dumps(policy, indent=2));(root/'policy.json').chmod(0o600)
launcher = repo/'scripts/launch.py'
launch = [sys.executable,str(launcher),'--workspace',str(root)]
mcp = {'mcpServers':{'agentic-crm':{'command':sys.executable,'args':[str(launcher),'--workspace',str(root),'mcp']}}}
(root/'mcp.json').write_text(json.dumps(mcp, indent=2));(root/'mcp.json').chmod(0o600)
for agent_id, role in agents[1:]:
    if role in ('approver','worker'): continue
    cfg = {'mcpServers':{'agentic-crm':{'command':sys.executable,'args':[str(launcher),'--workspace',str(root),'--agent',agent_id,'mcp']}}}
    out = tokens_dir/f'{agent_id}.mcp.json';out.write_text(json.dumps(cfg, indent=2));out.chmod(0o600)
def call(name):
    process = subprocess.run(launch+['call','--tool',name],input='{}',capture_output=True,text=True,timeout=30)
    if process.returncode:
        raise RuntimeError('Readiness tool failed: '+process.stderr)
    return json.loads(process.stdout)['data']
ready = call('crm_readiness')
if not (ready['core_ready'] and ready['brain_available'] and ready['tasks_available']):
    raise SystemExit('Provider readiness failed. Review private config; no fallback brain or task store was selected.')
worker = None
if not args.no_worker:
    log = open(root/'worker.log', 'a');os.chmod(root/'worker.log',0o600)
    worker = subprocess.Popen([sys.executable,str(launcher),'--workspace',str(root),'--agent','worker','work','--interval',args.worker_interval,'--max-jobs','5'],stdin=subprocess.DEVNULL,stdout=log,stderr=log,start_new_session=True)
    log.close()
    try:
        deadline=time.monotonic()+15
        while time.monotonic()<deadline:
            if worker.poll() is not None: raise RuntimeError('Worker exited; inspect private worker.log')
            ready=call('crm_readiness')
            if ready['background_worker_last_cycle']:
                if not (ready['core_ready'] and ready['brain_available'] and ready['tasks_available']):
                    raise RuntimeError('Provider became unavailable during activation')
                break
            time.sleep(.1)
        else: raise RuntimeError('No worker heartbeat received')
    except BaseException:
        if worker.poll() is None:worker.terminate();worker.wait(timeout=10)
        raise
    (root/'worker.pid').write_text(str(worker.pid)+'\n')
report={'backup':backup_report,'repository':'https://github.com/criptogus/agentic-crm','workspace':str(root),'mcp_config':str(root/'mcp.json'),'worker_started':worker is not None,'readiness':ready,'agents':{a:dict(role=(r or 'legacy-all-scopes'), **org.get(a, {})) for a,r in agents},'agent_mcp_configs':str(tokens_dir),'approver_token':str(tokens_dir/'approver.token'),'host_next_step':'Register mcp.json and follow skills/grokbot/SKILL.md; the host supplies reasoning and its own model credentials.'}
(root/'setup-report.json').write_text(json.dumps(report,indent=2));(root/'setup-report.json').chmod(0o600)
print(json.dumps(report,indent=2))
