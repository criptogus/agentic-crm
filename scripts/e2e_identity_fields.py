#!/usr/bin/env python3
"""Real-binary identity and doctor checks with synthetic external notes."""
import hashlib, json, pathlib, subprocess, sys, tempfile

binary = str(pathlib.Path(sys.argv[1]).resolve())
with tempfile.TemporaryDirectory(prefix='crm-identity-') as tmp:
    root = pathlib.Path(tmp)
    people = root / 'People'
    people.mkdir()
    config = root / 'config.json'
    config.write_text(json.dumps({'mode': 'markdown', 'root': '.', 'namespace': 'synthetic', 'mappings': [{'folder': 'People', 'kind': 'person', 'name_field': 'title', 'id_field': 'id', 'identity_fields': ['external_id', 'email']}]}))
    note = people / 'one.md'
    content = '---\ntitle: Synthetic\nexternal_id: "  SAMPLE-KEY  "\n---\n'
    note.write_text(content)
    def run(command):
        return subprocess.run([binary, command, '--config', str(config)], capture_output=True, text=True)
    before = run('search')
    assert before.returncode == 0, before.stderr
    entity = json.loads(before.stdout)[0]
    assert entity['id'] == 'synthetic:external_id:' + hashlib.sha256(b'sample-key').hexdigest()[:24]
    note.rename(people / 'renamed.md')
    after = run('search')
    assert json.loads(after.stdout)[0]['id'] == entity['id']
    doctor = json.loads(run('doctor').stdout)
    assert doctor['identity']['identity_sources'] == {'id_field': 0, 'identity_fields': 1, 'path': 0}
    (people / 'two.md').write_text('---\ntitle: Other\nexternal_id: sample-key\n---\n')
    result = run('doctor')
    doctor = json.loads(result.stdout)
    assert doctor['entities'] == 0 and len(doctor['issues']) == 2
    assert len(doctor['identity']['duplicate_ids']) == 1
    assert 'sample-key' not in (result.stdout + result.stderr).lower()
    assert (people / 'renamed.md').read_text() == content
print('stable identity CLI and doctor: PASS')
