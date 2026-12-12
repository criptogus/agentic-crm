#!/usr/bin/env python3
"""Exercise an actual two-binary schema transition on a disposable CRM only."""
import argparse
import filecmp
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


def encrypted_drill(old, new, root, before, after):
    ws, sealed, key = root/'external-ws', root/'sealed', root/'identity'
    external = root/'source'
    (external/'People').mkdir(parents=True)
    (external/'People'/'one.md').write_text('---\nid: one\ntitle: Synthetic\n---\n')
    execute(old,ws,'init')
    recipient = json.loads(subprocess.check_output([old,'backup-keygen','--out',key],timeout=30))['recipient']
    config=dict(mode='markdown',root=str(external),namespace='demo',
                mappings=[dict(folder='People',kind='person',name_field='title',id_field='id')],
                backup=dict(dir=str(sealed),recipients=[recipient]))
    (ws/'config.json').write_text(json.dumps(config))
    manifest=json.loads(subprocess.check_output([old,'backup','--workspace',ws],timeout=60))
    archive=sealed/manifest['file']
    external.rename(root/'source-offline')
    with key.open('rb') as identity:
        report=json.loads(subprocess.check_output([new,'verify-backup','--offline','--identity','-',
                                                   '--from',archive],stdin=identity,timeout=60))
    if report!=dict(archive_verified=True,sha256=manifest['sha256'],schema_version=before,
                    integrity='ok',runtime_verified=False,external_sources_checked=False) or external.exists():
        raise ValueError('offline verification evidence mismatch')
    if before == after:
        (root/'source-offline').rename(external)
        restored = root/'recovered'
        subprocess.run([new,'restore','--from',archive,'--identity',key,'--workspace',restored],
                       check=True,capture_output=True,timeout=60)
        with closing(sqlite3.connect(restored/'crm.db')) as db:
            if db.execute('PRAGMA integrity_check').fetchall()!=[('ok',)] or db.execute('PRAGMA user_version').fetchone()!=(after,):
                raise ValueError('same-schema recovery failed')
        return
    attempt=subprocess.run([new,'restore','--from',archive,'--identity',key,'--workspace',root/'invalid'],
                           capture_output=True,timeout=60)
    if not attempt.returncode or (root/'invalid').exists():
        raise ValueError('ordinary restore accepted incompatible backup')


def verify(old, new, before, after, encrypted, require_offer_index=False):
    if before > after or filecmp.cmp(old,new,shallow=False):
        raise ValueError('two distinct binaries and a nondecreasing schema are required')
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
        with closing(sqlite3.connect(ws/'crm.db')) as db:
            indexed = any(row[1]=='deals_offer_bucket' for row in db.execute('PRAGMA index_list(deals)'))
            if require_offer_index and not indexed:
                raise ValueError('missing targeted offer index after migration')
        ws.rename(Path(tmp)/'upgraded')
        shutil.copytree(snapshot,ws)
        if not write(old)['replayed'] or state(ws,before) != original:
            raise ValueError('restored workspace failed replay')
        if encrypted:
            encrypted_drill(old,new,Path(tmp).resolve(),before,after)
        print(json.dumps(dict(offer_index=indexed,encrypted_checked=encrypted,before=before,after=after,deal_count=1,upgrade=True,restore=True,replay=True)))


if __name__ == '__main__':
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument('--old', type=Path, required=True)
    p.add_argument('--new', type=Path, required=True)
    p.add_argument('--before', type=int, required=True)
    p.add_argument('--after', type=int, required=True)
    p.add_argument('--encrypted',action='store_true',help='Also test offline ciphertext recovery on a compatible verifier')
    p.add_argument('--require-offer-index',action='store_true',help='Require the v0.30 targeted customer index')
    verify(**vars(p.parse_args()))
