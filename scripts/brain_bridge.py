#!/usr/bin/env python3
"""Publish an owner-approved SQLite entity change feed for a read-only JSON brain."""
import argparse
import datetime as dt
import json
import os
from pathlib import Path
import re
import sqlite3
import tempfile

KEY = re.compile(r'[A-Za-z0-9][A-Za-z0-9_.-]{0,127}')
LIMIT = 16 << 20


def project(database, directory, namespace, refresh):
    if not KEY.fullmatch(namespace) or not database.is_file() or not directory.is_dir():
        raise ValueError('invalid namespace or missing source/output directory')
    target = directory / 'entities.json'
    if target.is_symlink() or database.resolve() == target.resolve():
        raise ValueError('unsafe output')
    # Exclusive publication across local adapter invocations. A crash leaves
    # the lock for owner inspection instead of risking a stale overwrite.
    lock = directory / '.entities.lock'
    lock.touch(mode=0o600, exist_ok=False)
    try:
        old = {}
        cursor = 0
        if target.exists():
            if target.stat().st_size > LIMIT:
                raise ValueError('oversize checkpoint')
            previous = json.loads(target.read_bytes())
            if previous['version'] != 1 or previous['namespace'] != namespace:
                raise ValueError('unexpected checkpoint')
            cursor = previous['cursor']
            old = {row['id']: row for row in previous['entities']}
            if not old or len(old) != len(previous['entities']) or type(cursor) is not int or cursor < 1:
                raise ValueError('invalid checkpoint')
        db = sqlite3.connect(database.resolve().as_uri() + '?mode=ro', uri=True)
        try:
            db.execute('PRAGMA query_only=ON')
            db.execute('PRAGMA trusted_schema=OFF')
            db.execute('BEGIN')
            if old:
                # Verify the retained projection against the authority before
                # extending its freshness, even when only one entity changed.
                prior = db.execute("""
                    SELECT revision,id,kind,CASE WHEN deleted=1 THEN '' ELSE name END,
                           deleted,status,confidentiality FROM (
                      SELECT *, row_number() OVER (PARTITION BY id ORDER BY revision DESC) AS rank_at_cursor
                      FROM brain_entities_v1 WHERE namespace=? AND revision<=?
                    ) WHERE rank_at_cursor=1 LIMIT 10001""", (namespace, cursor)).fetchall()
                expected = [(r['revision'], r['id'], r['kind'], r['name'], int(r['deleted']),
                             r['status'], r['confidentiality']) for r in old.values()]
                if sorted(prior) != sorted(expected):
                    raise ValueError('checkpoint does not match authoritative state')
            query = ('SELECT revision,id,kind,name,deleted,status,confidentiality FROM brain_entities_v1 '
                     'WHERE namespace=? AND revision>? ORDER BY revision LIMIT 10001')
            events = db.execute(query, (namespace, max(0, cursor-1))).fetchall()
        finally:
            db.close()
        rows = old.copy()
        count = 0
        for rev, key, kind, name, deleted, status, level in events:
            if (type(rev) is not int or not KEY.fullmatch(key) or kind not in ('person', 'organization')
                    or type(deleted) is not int or deleted not in (0, 1)
                    or not all(isinstance(v, str) for v in (name, status, level))
                    or (not deleted and (not name.strip() or len(name.encode()) > 512))
                    or (key in rows and rows[key]['kind'] != kind)):
                raise ValueError('invalid event or changed entity kind')
            row = dict(id=key, revision=rev, kind=kind, name='' if deleted else name,
                       deleted=bool(deleted), status=status, confidentiality=level)
            if cursor and count == 0:
                if rev != cursor or old.get(key) != row:
                    raise ValueError('source history changed at checkpoint')
            elif rev != cursor + 1:
                raise ValueError('missing or repeated revision')
            rows[key] = row
            cursor = rev
            count += 1
        changes = count - int(bool(old))
        if not events or count > 10000 or len(rows) > 10000 or (not changes and not refresh):
            raise ValueError('missing checkpoint, empty, unchanged or excessive batch')
        payload = json.dumps(dict(version=1, namespace=namespace, cursor=cursor,
                                  generated_at=dt.datetime.now(dt.timezone.utc).isoformat(),
                                  entities=list(rows.values())), ensure_ascii=False).encode()
        if len(payload) > LIMIT:
            raise ValueError('oversize projection')
        with tempfile.NamedTemporaryFile(dir=directory, delete=False) as tmp:
            try:
                tmp.write(payload)
                tmp.flush()
                os.fsync(tmp.fileno())
                os.replace(tmp.name, target)
            finally:
                Path(tmp.name).unlink(missing_ok=True)
        return dict(cursor=cursor, changes=changes, active=sum(not r['deleted'] for r in rows.values()))
    finally:
        lock.unlink()


if __name__ == '__main__':
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--database', type=Path, required=True)
    parser.add_argument('--directory', type=Path, required=True)
    parser.add_argument('--namespace', required=True)
    parser.add_argument('--refresh', action='store_true', help='explicitly attest an unchanged source')
    args = parser.parse_args()
    try:
        print(json.dumps(project(**vars(args))))
    except (OSError, ValueError, KeyError, TypeError, sqlite3.Error):
        parser.error('publication failed: check source, cursor, lock, changes and bounds')
