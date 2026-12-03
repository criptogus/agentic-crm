#!/usr/bin/env python3
"""Coexistence shim: keep a legacy lookup command working while trying the CRM first.

Usage (same arguments as your legacy tool):
  CRM_BACKEND=agentic LEGACY_CMD="python3 legacy_lookup.py" lookup_shim.py "Maria"

- CRM_BACKEND=legacy (default) runs only the legacy command: zero risk.
- CRM_BACKEND=agentic asks the CRM (crm call ... crm_search); if it fails, times out
  or finds nothing, it falls back to the legacy command and says so on stderr.
- Every call appends one line to $SHIM_LOG (default ~/.crm-shim.log): backend used,
  fallback reason, latency. `lookup_shim.py --stats` prints the fallback rate, the
  number to watch before promoting the CRM (target < 2%).
Nothing here is specific to one company: point LEGACY_CMD at your tool.
"""
import json, os, shlex, subprocess, sys, time, pathlib

LOG = pathlib.Path(os.environ.get('SHIM_LOG', '~/.crm-shim.log')).expanduser()
CRM = shlex.split(os.environ.get('CRM_CMD', 'crm call --remote http://127.0.0.1:7331 --token-file ' + os.path.expanduser('~/.crm/agent.token')))
LEGACY = shlex.split(os.environ.get('LEGACY_CMD', ''))
TIMEOUT = float(os.environ.get('CRM_TIMEOUT', '2'))

def log(backend, reason, started):
    try:
        with LOG.open('a') as f:
            f.write(json.dumps({'at': time.time(), 'backend': backend, 'fallback_reason': reason, 'ms': int((time.time() - started) * 1000)}) + '\n')
    except OSError:
        pass

def legacy(args, reason, started):
    if not LEGACY:
        print('No LEGACY_CMD configured', file=sys.stderr)
        return 2
    if reason:
        print(f'[shim] CRM unavailable ({reason}); using legacy lookup', file=sys.stderr)
    log('legacy', reason, started)
    return subprocess.call(LEGACY + args)

def stats():
    rows = [json.loads(l) for l in LOG.read_text().splitlines() if l.strip()] if LOG.exists() else []
    tried = [r for r in rows if r['backend'] == 'agentic' or r['fallback_reason']]
    fb = [r for r in tried if r['fallback_reason']]
    print(json.dumps({'calls': len(rows), 'crm_attempts': len(tried), 'fallbacks': len(fb), 'fallback_rate': round(len(fb) / len(tried), 4) if tried else None}))
    return 0

def main(args):
    if args[:1] == ['--stats']:
        return stats()
    started = time.time()
    if os.environ.get('CRM_BACKEND', 'legacy') != 'agentic':
        return legacy(args, None, started)
    query = ' '.join(a for a in args if not a.startswith('-'))
    try:
        p = subprocess.run(CRM + ['--tool', 'crm_search'], input=json.dumps({'query': query, 'limit': 10, 'fields': ['role', 'company']}),
                           capture_output=True, text=True, timeout=TIMEOUT)
        result = json.loads(p.stdout or '{}')
    except (subprocess.TimeoutExpired, OSError, ValueError) as e:
        return legacy(args, type(e).__name__, started)
    if not result.get('ok'):
        return legacy(args, (result.get('error') or {}).get('code', 'error'), started)
    items = result['data']['items']
    if not items:
        return legacy(args, 'empty', started)
    for it in items:
        extra = ', '.join(f'{k}: {v}' for k, v in (it.get('fields') or {}).items())
        print(f"{it['name']} ({it['kind']}) {extra}".rstrip())
    log('agentic', None, started)
    return 0

if __name__ == '__main__':
    sys.exit(main(sys.argv[1:]))
