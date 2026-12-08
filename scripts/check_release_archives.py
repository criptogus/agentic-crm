#!/usr/bin/env python3
"""Check all five downloaded release archives without extracting or executing them."""
import argparse, hashlib, json, pathlib, re, tarfile, zipfile
p=argparse.ArgumentParser();p.add_argument('--version',required=True);p.add_argument('--directory',required=True);p.add_argument('--output',required=True);a=p.parse_args()
if not re.fullmatch(r'v\d+\.\d+\.\d+(?:-[A-Za-z0-9.-]+)?',a.version):p.error('invalid release version')
root=pathlib.Path(a.directory);checks=[]
try:
 sums={}
 for line in (root/'SHA256SUMS').read_text().splitlines():
  digest,name=line.split()
  if name in sums or not re.fullmatch('[0-9a-f]{64}',digest) or pathlib.PurePosixPath(name).name!=name:raise ValueError('invalid checksum manifest')
  sums[name]=digest
 for target in ['linux-amd64','linux-arm64','darwin-amd64','darwin-arm64','windows-amd64']:
  stem=f'crm-{a.version}-{target}';name=stem+('.zip' if target.startswith('windows') else '.tar.gz');archive=root/name
  if hashlib.sha256(archive.read_bytes()).hexdigest()!=sums.get(name):raise ValueError('checksum mismatch: '+name)
  if name.endswith('.zip'):
   with zipfile.ZipFile(archive) as f:names=f.namelist()
  else:
   with tarfile.open(archive) as f:
    members=f.getmembers()
    if any(m.issym() or m.islnk() for m in members):raise ValueError('unexpected archive link: '+name)
    names=[m.name for m in members]
  if any(not pathlib.PurePosixPath(n).parts or pathlib.PurePosixPath(n).is_absolute() or '..' in pathlib.PurePosixPath(n).parts or pathlib.PurePosixPath(n).parts[0]!=stem for n in names):raise ValueError('unsafe archive member: '+name)
  for required in ['crm.exe' if target.startswith('windows') else 'crm','AGENTS.md','docs/AGENT-FULL-PROFILE.md','scripts/verify.py','scripts/e2e_console.py',f'prompts/upgrade-{a.version}-and-validate.md']:
   if stem+'/'+required not in names:raise ValueError('missing packaged file: '+required)
  checks.append({'archive':name,'sha256':sums[name],'status':'passed'})
 report={'version':a.version,'passed':len(checks),'failed':0,'checks':checks,'scope':'checksums and archive contents; not execution of every target'}
except (OSError,ValueError,tarfile.TarError,zipfile.BadZipFile) as e:
 report={'version':a.version,'passed':len(checks),'failed':1,'checks':checks,'error':str(e)}
out=pathlib.Path(a.output);out.parent.mkdir(parents=True,exist_ok=True);out.write_text(json.dumps(report,indent=2)+'\n');print(json.dumps(report));raise SystemExit(1 if report['failed'] else 0)
