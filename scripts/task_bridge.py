#!/usr/bin/env python3
"""Publish a bounded, read-only SQLite task projection for the CRM JSON provider."""
import argparse
import datetime as dt
import hashlib
import json
import os
from pathlib import Path
import re
import sqlite3
import tempfile
import time


def identifier(value):
    if not isinstance(value, str) or not re.fullmatch(r'[A-Za-z_][A-Za-z0-9_]*', value):
        raise ValueError('table and column names must be simple SQL identifiers')
    return '"' + value + '"'


def snapshot(database, mapping):
    if not isinstance(mapping, dict) or not isinstance(mapping.get('columns'), dict) or not isinstance(mapping.get('states'), dict):
        raise ValueError('mapping, columns and states must be objects')
    columns = mapping['columns']
    required = {'id', 'title', 'owner', 'state', 'revision'}
    if not required <= columns.keys() or set(columns) - required - {'completion_evidence'}:
        raise ValueError('mapping requires id, title, owner, state and revision columns')
    states = mapping['states']
    if not states or any(v not in ('open', 'done', 'canceled', 'withhold') for v in states.values()):
        raise ValueError('states must explicitly map to open, done, canceled or withhold')
    if 'done' in states.values() and 'completion_evidence' not in columns:
        raise ValueError('done mapping requires completion_evidence')
    if not database.is_file():
        raise ValueError('canonical database is missing; no fallback')
    query = 'SELECT ' + ', '.join(identifier(v) + ' AS ' + identifier(k) for k, v in columns.items())
    query += ' FROM ' + identifier(mapping['table']) + ' LIMIT 10001'
    # mode=ro includes committed WAL state and cannot silently create a new database.
    con = sqlite3.connect(database.resolve().as_uri() + '?mode=ro', uri=True, timeout=10)
    con.row_factory = sqlite3.Row
    try:
        con.execute('PRAGMA query_only=ON')
        rows = [dict(r) for r in con.execute(query)]
    finally:
        con.close()
    if not rows or len(rows) > 10000:
        raise ValueError('canonical source must contain 1..10000 rows')
    tasks, seen, withheld = [], set(), 0
    for row in rows:
        if any(not isinstance(row[k], str) or not row[k].strip() for k in required):
            raise ValueError('canonical task has a missing or non-text required value')
        if row['id'] in seen:
            raise ValueError('duplicate canonical task ID')
        seen.add(row['id'])  # IDs are opaque; never trim, merge or reassign them.
        if row['state'] not in states:
            raise ValueError('unmapped canonical task state')
        state = states[row['state']]
        if state == 'withhold':
            withheld += 1
            continue
        if state == 'done' and (not isinstance(row.get('completion_evidence'), str)
                                or not row['completion_evidence'].strip()):
            raise ValueError('completed task lacks source evidence')
        revision = hashlib.sha256(json.dumps(row, sort_keys=True, ensure_ascii=False).encode()).hexdigest()
        task = {k: row[k] for k in ('id', 'title', 'owner')}
        task.update(state=state, revision=revision)
        if len(task['id'].encode()) > 300 or len(task['title'].encode()) > 300 or len(task['owner'].encode()) > 200:
            raise ValueError('canonical title or owner exceeds CRM limits')
        tasks.append(task)
    if not tasks:
        raise ValueError('no eligible canonical tasks; refusing empty integration success')
    tasks.sort(key=lambda t: t['id'])
    payload = {'generated_at': dt.datetime.now(dt.timezone.utc).isoformat(), 'tasks': tasks}
    raw = json.dumps(payload, ensure_ascii=False).encode()
    if len(raw) > 1 << 20:
        raise ValueError('snapshot exceeds the CRM 1 MiB limit')
    return raw, {'tasks': len(tasks), 'withheld': withheld, 'read_only': True}


def publish(database, mapping, output):
    # Refuse replacing any configured input, including symlink aliases.
    if (output.resolve() in {database.resolve(), Path(str(database.resolve()) + '-wal'),
                             Path(str(database.resolve()) + '-shm'), Path(str(database.resolve()) + '-journal')} or output.is_symlink()
            or (output.exists() and database.exists() and os.path.samefile(output, database))):
        raise ValueError('output must be separate from the source and not a symlink')
    if output.exists():
        previous = json.loads(output.read_text())
        if not isinstance(previous, dict) or set(previous) != {'generated_at', 'tasks'}:
            raise ValueError('existing output is not a task snapshot')
    raw, report = snapshot(database, mapping)
    output.parent.mkdir(parents=True, exist_ok=True, mode=0o700)
    fd, temporary = tempfile.mkstemp(prefix='.crm-tasks-', dir=output.parent)
    try:
        with os.fdopen(fd, 'wb') as stream:
            stream.write(raw)
            stream.flush()
            os.fsync(stream.fileno())
        os.replace(temporary, output)
    finally:
        if os.path.exists(temporary):
            os.unlink(temporary)
    return report


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument('--database', type=Path, required=True)
    p.add_argument('--mapping', type=Path, required=True)
    p.add_argument('--output', type=Path, required=True)
    p.add_argument('--interval', type=int, default=0, help='0 = once; 1..30 seconds = foreground loop')
    a = p.parse_args()
    if a.interval < 0 or a.interval > 30:
        p.error('--interval must be 0..30')
    try:
        if a.output.resolve() == a.mapping.resolve():
            raise ValueError('output cannot replace the mapping')
        mapping = json.loads(a.mapping.read_text())
        while True:
            print(json.dumps(publish(a.database, mapping, a.output)), flush=True)
            if not a.interval:
                return 0
            time.sleep(a.interval)
    except (OSError, ValueError, KeyError, TypeError, sqlite3.Error) as exc:
        # No task body, SQL query or source path in operational output.
        print(json.dumps({'ok': False, 'error': type(exc).__name__,
                          'recovery': 'Check the source and mapping. Last snapshot is not refreshed; CRM freshness limits apply.'}))
        return 1


if __name__ == '__main__':
    raise SystemExit(main())
