#!/usr/bin/env python3
"""Exercise an actual two-binary schema transition on a disposable CRM only."""
import argparse
from contextlib import closing
import json
from pathlib import Path
import shutil
import sqlite3
import subprocess
import tempfile


def execute(binary, ws, *args, payload=None):
    cmd = [str(binary), *args, '--workspace', str(ws)]
    p = subprocess.run(cmd, input=json.dumps(payload), text=True, capture_output=True, timeout=60)
    if p.returncode:
        raise RuntimeError(p.stderr or p.stdout)
    return json.loads(p.stdout) if args[0] == "call" else None


def state(ws, schema):
    with closing(sqlite3.connect(ws/'crm.db')) as db:
        if db.execute('PRAGMA integrity_check').fetchall() != [('ok',)] or db.execute('PRAGMA foreign_key_check').fetchall():
            raise ValueError('integrity check failed')
        if db.execute('PRAGMA user_version').fetchone() != (schema,):
            raise ValueError('unexpected schema')
        if schema >= 22:
            for table in ('decision_policy','result_corrections'):
                db.execute('SELECT * FROM '+table+' LIMIT 1')
        deals = db.execute('SELECT id,payload,version FROM deals ORDER BY id').fetchall()
        if len(deals) != 1:
            raise ValueError('expected exactly one synthetic deal')
        return deals, (ws/'config.json').read_bytes()


def verify(old, new, before, after):
    if old.samefile(new) or before >= after:
        raise ValueError('two distinct binaries and an increasing schema are required')
    with tempfile.TemporaryDirectory() as tmp:
        ws = Path(tmp).resolve()/'workspace'
        snapshot = Path(tmp)/'backup'
        execute(old, ws, 'init')
        payload = {'key':'upgrade-fixture','opportunity':{'title':'Synthetic upgrade','stage':'lead',
                                                          'currency':'USD','amount_minor':199}}
        def write(binary):
            return execute(binary,ws,'call','--tool','crm_save_opportunity',payload=payload)['data']
        write(old)
        original = state(ws,before)
        shutil.copytree(ws,snapshot)
        if not write(new)['replayed'] or state(ws,after) != original:
            raise ValueError('upgrade changed state or lost idempotency')
        ws.rename(Path(tmp)/'upgraded')
        shutil.copytree(snapshot,ws)
        if not write(old)['replayed'] or state(ws,before) != original:
            raise ValueError('restored workspace failed replay')
        print(json.dumps(dict(before=before,after=after,deal_count=1,upgrade=True,restore=True,replay=True)))


if __name__ == '__main__':
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument('--old', type=Path, required=True)
    p.add_argument('--new', type=Path, required=True)
    p.add_argument('--before', type=int, required=True)
    p.add_argument('--after', type=int, required=True)
    verify(**vars(p.parse_args()))
