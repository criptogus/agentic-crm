#!/usr/bin/env python3
"""Installer E2E: build a release archive like release.yml, install it with
scripts/install.sh from a local file:// mirror (checksum verified), run setup with
--mode and --language, and check a tampered archive is refused."""
import hashlib, json, os, pathlib, platform, shutil, subprocess, sys, tarfile, tempfile

binary = str(pathlib.Path(sys.argv[1]).resolve())
repo = pathlib.Path(__file__).resolve().parents[1]
system = {'Linux': 'linux', 'Darwin': 'darwin'}.get(platform.system())
arch = {'x86_64': 'amd64', 'amd64': 'amd64', 'arm64': 'arm64', 'aarch64': 'arm64'}.get(platform.machine().lower())
if not system or not arch or not shutil.which('curl'):
    print(json.dumps({'skipped': 'installer E2E needs Linux/macOS, amd64/arm64 and curl'}))
    sys.exit(0)
version = 'v0.0.0-e2e'
checks = []
with tempfile.TemporaryDirectory(prefix='crm-install-') as tmp:
    tmp = pathlib.Path(tmp)
    mirror = tmp / 'mirror' / version
    name = f'crm-{version}-{system}-{arch}'
    stage = tmp / 'stage' / name
    stage.mkdir(parents=True)
    shutil.copy(binary, stage / 'crm')
    mirror.mkdir(parents=True)
    archive = mirror / f'{name}.tar.gz'
    with tarfile.open(archive, 'w:gz') as tar:
        tar.add(stage, arcname=name)
    (mirror / 'SHA256SUMS').write_text(f'{hashlib.sha256(archive.read_bytes()).hexdigest()}  {archive.name}\n')

    env = dict(os.environ, HOME=str(tmp / 'home'), CRM_VERSION=version, CRM_DOWNLOAD_BASE=(tmp / 'mirror').as_uri(), CRM_INSTALL_DIR=str(tmp / 'release'))
    ws = tmp / 'ws'
    p = subprocess.run(['sh', str(repo / 'scripts/install.sh'), '--workspace', str(ws), '--mode', 'autonomous', '--language', 'pt-BR', '--no-worker'],
                       env=env, capture_output=True, text=True, timeout=120)
    assert p.returncode == 0, p.stderr
    report = json.loads(p.stdout)
    assert report['execution_mode'] == 'autonomous', report
    assert pathlib.Path(report['owner_approval']['token_file']).exists(), report
    config = json.loads((ws / 'config.json').read_text())
    assert config['execution']['mode'] == 'autonomous' and config['language'] == 'pt-BR', config
    assert not (ws / 'tokens' / 'owner.mcp.json').exists(), 'owner credential must not get an agent MCP config'
    checks.append('install.sh verifies the checksum, installs the binary and runs setup with mode and language')

    owner = subprocess.run([str(ws / 'bin/crm'), 'call', '--workspace', str(ws), '--token-file', report['owner_approval']['token_file'], '--tool', 'crm_status'],
                           input='{"section":"capabilities"}', capture_output=True, text=True, timeout=30)
    caps = json.loads(owner.stdout)['data']
    assert caps['owner_language'] == 'pt-BR' and caps['approval_policy']['mode'] == 'autonomous', caps
    assert 'crm_revenue' not in caps['tools'] and 'crm_marketing' not in caps['tools'], caps['tools']
    checks.append('fresh workspace reports the chosen mode and owner language; revenue and marketing are off by default')

    full_ws = tmp / 'full-profile'
    full = subprocess.run(['sh', str(repo / 'scripts/install.sh'), '--workspace', str(full_ws), '--profile', 'agent-full', '--mode', 'approval', '--no-worker'],
                          env=env, capture_output=True, text=True, timeout=120)
    assert full.returncode == 0, full.stderr
    full_report = json.loads(full.stdout)
    assert full_report['profile'] == 'agent-full' and full_report['execution_mode'] == 'approval'
    assert len(full_report['profile_readiness']['modules']) == 8 and all(full_report['profile_readiness']['modules'].values())
    assert not full_report['profile_readiness']['configuration_ready'], 'empty native memory must not claim readiness'
    checks.append('installer forwards agent-full to the packaged binary and preserves approval mode')

    archive.write_bytes(archive.read_bytes() + b'tampered')
    bad = subprocess.run(['sh', str(repo / 'scripts/install.sh'), '--workspace', str(tmp / 'ws2')], env=dict(env, CRM_INSTALL_DIR=str(tmp / 'release2')),
                         capture_output=True, text=True, timeout=120)
    assert bad.returncode != 0 and 'checksum mismatch' in bad.stderr and not (tmp / 'release2' / version / 'crm').exists() and not (tmp / 'ws2').exists(), bad.stderr
    checks.append('tampered archive is refused before anything is installed')

    for flag in (['--mode', 'sometimes'], ['--language', 'fr']):
        rejected = subprocess.run([binary, 'setup', '--workspace', str(tmp / 'ws3')] + flag + ['--no-worker'], capture_output=True, text=True, timeout=30)
        assert rejected.returncode != 0 and not (tmp / 'ws3').exists(), flag
    checks.append('setup rejects unknown modes and languages before creating files')
print(json.dumps({'passed': len(checks), 'checks': checks}))
