"""Compare stable entity identities and writer authority across four real CLI configurations."""
import json
from pathlib import Path
import sqlite3
import subprocess
import sys
import tempfile

binary = Path(sys.argv[1]).resolve()


def run(args, payload=None, success=True):
    result = subprocess.run(args, input=json.dumps(payload), text=True, capture_output=True, timeout=40)
    assert (result.returncode == 0) == success, (args, result.stdout, result.stderr)
    return json.loads(result.stdout) if result.stdout else {}


with tempfile.TemporaryDirectory() as tmp:
    root = Path(tmp)
    source = root/'events.db'
    projection = root/'projection'
    projection.mkdir()
    snapshot = projection/'entities.json'
    bridge = [sys.executable, Path(__file__).with_name('brain_bridge.py'), '--namespace', 'demo',
              '--database', source, '--directory', projection]
    with sqlite3.connect(source) as db:
        db.execute('CREATE TABLE brain_entities_v1(namespace,revision INTEGER PRIMARY KEY,id,kind,name,deleted,status,confidentiality)')
        def publish(revision, name, deleted=0, success=True):
            db.execute("INSERT INTO brain_entities_v1 VALUES ('demo',?,'one','person',?,?,'active','public')",
                       (revision, name, deleted))
            db.commit()
            before = source.read_bytes()
            result = run(bridge, success=success)
            assert before == source.read_bytes()
            if success:
                assert result['cursor'] == revision and result['changes'] == 1

        publish(1, 'First')
        run(bridge, success=False)
        assert run(bridge+['--refresh'])['changes'] == 0
        for mode in ['native', 'markdown', 'nested', 'json']:
            ws = root/(mode+'-ws')
            setup = [binary, 'setup', '--workspace', ws, '--profile', 'agent-full', '--no-worker']
            namespace = 'demo'
            if mode != 'native':
                config = dict(mode='json', namespace=namespace, root=str(projection), tasks={'mode':'native'})
                if mode != 'json':
                    folder, key, title = ('People','id','title') if mode == 'markdown' else ('Notes/Contacts','uid','display')
                    base = root/mode
                    (base/folder).mkdir(parents=True)
                    note = base/folder/'one.md'
                    config.update(mode='markdown', root=str(base), mappings=[dict(folder=folder,kind='person',id_field=key,name_field=title)])
                    note.write_text(f'---\n{key}: one\n{title}: First\n---\n')
                cfg = root/(mode+'.json')
                cfg.write_text(json.dumps(config))
                setup.extend(['--brain-config', cfg])
            run(setup)
            if mode == 'native':
                actual = json.loads((ws/'config.json').read_text())
                namespace = actual['namespace']
                mapping = next(m for m in actual['mappings'] if m['kind']=='person')
                note = ws/actual['root']/mapping['folder']/'one.md'
                note.write_text('---\nid: one\ntype: person\ntitle: First\n---\n')
            def call(tool, args, success=True):
                return run([binary,'call','--workspace',ws,'--token-file',ws/'grokbot.token','--tool',tool],args,success)
            def get(expected=None):
                response = call('crm_get_entity',{'id':namespace+':one'},expected is not None)
                if expected:
                    assert response['ok'] and expected in json.dumps(response['data']), response
                else:
                    assert not response['ok'] and response['error']['code']=='not_found',response
            get('First')
            if mode != 'native':
                call('crm_save_entity',{'key':'denied','entity':{'kind':'person','name':'Forbidden'}},False)
            if mode=='json':
                publish(2,'Renamed')
            else:
                note = note.rename(note.with_name('moved.md'))
                note.write_text(note.read_text().replace('First','Renamed'))
            get('Renamed')
            if mode=='json':
                publish(3,'',1)
            else:
                saved = note.read_bytes()
                note.unlink()
            get()
            if mode=='json':
                publish(4,'Renamed')
            else:
                note.write_bytes(saved)
            get('Renamed')
            print(mode, 'stable ID, rename, delete and restore passed')
        saved = snapshot.read_bytes()
        altered = json.loads(saved)
        altered['entities'][0]['name']='Changed outside source'
        snapshot.write_text(json.dumps(altered))
        run(bridge+['--refresh'],success=False)
        snapshot.write_bytes(saved)
        publish(6,'Skipped',success=False)
        assert snapshot.read_bytes()==saved
        for bad in [dict(namespace='other'),dict(generated_at='2000-01-01T00:00:00Z'),dict(cursor=9)]:
            snapshot.write_text(json.dumps(dict(json.loads(saved),**bad)))
            call('crm_get_entity',{'id':'demo:one'},False)
        for field, value in [('confidentiality','secret'), ('status','archived')]:
            data=json.loads(saved)
            data['entities'][0][field]=value
            snapshot.write_text(json.dumps(data))
            get()
