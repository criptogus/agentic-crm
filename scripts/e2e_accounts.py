#!/usr/bin/env python3
"""Accounts E2E through the real CLI: duplicate detection, an explicit merge by
crm_manager (an SDR is refused), references repointed, merged IDs resolving to
the survivor, and headquarters/branch rollup."""
import json, pathlib, subprocess, sys, tempfile

binary = str(pathlib.Path(sys.argv[1]).resolve())
checks = []
with tempfile.TemporaryDirectory(prefix='crm-accounts-') as tmp:
    ws = pathlib.Path(tmp) / 'ws'
    subprocess.run([binary, 'setup', '--workspace', str(ws), '--agents', 'leads:lead_gen,sdr:sdr,ops:crm_manager', '--no-worker'], check=True, capture_output=True, timeout=120)

    def call(agent, tool, args, ok=True):
        p = subprocess.run([str(ws / 'bin/crm'), 'call', '--workspace', str(ws), '--token-file', str(ws / 'tokens' / f'{agent}.token'), '--tool', tool],
                           input=json.dumps(args), capture_output=True, text=True, timeout=30)
        r = json.loads(p.stdout)
        assert r['ok'] == ok, (agent, tool, r)
        return r.get('data') if ok else r['error']

    def entity(key, kind, name, meta):
        return call('leads', 'crm_save_entity', {'key': key, 'entity': {'kind': kind, 'name': name, 'metadata': meta}})['value']['id']

    a1 = entity('a1', 'person', 'Marina Costa', {'email': 'marina@acme.test', 'phone': '+55 31 99999-0000'})
    a2 = entity('a2', 'person', 'Marina  Costa', {'phone': '(31) 99999-0000'})
    hq = entity('hq', 'organization', 'Acme S/A', {'website': 'acme.test'})
    br = entity('br', 'organization', 'Acme Recife', {'parent_id': hq})
    dup_org = entity('hq2', 'organization', 'ACME', {'website': 'https://www.acme.test/contato'})
    groups = call('ops', 'crm_contacts', {'op': 'duplicates'})['groups']
    kinds = sorted((g['kind'], g['confidence']) for g in groups)
    assert kinds == [('organization', 'likely'), ('person', 'likely')], groups
    checks.append('duplicates found by phone and by website across formatting differences, nothing merged')

    deal = call('sdr', 'crm_save_opportunity', {'key': 'd1', 'opportunity': {'title': 'Branch pilot', 'stage': 'lead', 'currency': 'BRL', 'amount_minor': 70000, 'entity_id': br, 'contact_ids': [a2]}})['value']
    assert call('sdr', 'crm_contacts', {'op': 'merge', 'key': 'm', 'merge': {'survivor_id': a1, 'duplicate_id': a2, 'reason': 'same_phone'}}, ok=False)['code'] == 'forbidden'
    merged = call('ops', 'crm_contacts', {'op': 'merge', 'key': 'm', 'merge': {'survivor_id': a1, 'duplicate_id': a2, 'reason': 'same_phone'}})['value']
    assert merged['opportunities_repointed'] == 1, merged
    assert call('ops', 'crm_list_opportunities', {})['items'][0]['contact_ids'] == [a1]
    ctx = call('ops', 'crm_get_context', {'entity_id': a2})
    assert ctx['entity_id'] == a1 and ctx['merged_from'] == a2, ctx
    checks.append('explicit merge by crm_manager repoints opportunities; SDR refused; merged ID resolves to survivor')

    acct = call('ops', 'crm_get_context', {'entity_id': hq})['account']
    assert [s['id'] for s in acct['subsidiaries']] == [br], acct
    assert acct['family_open_total'] == [{'currency': 'BRL', 'open_opportunities': 1, 'open_amount_minor': 70000}], acct
    assert call('leads', 'crm_save_entity', {'key': 'cycle', 'entity': {'kind': 'organization', 'name': 'Loop', 'metadata': {'parent_id': a1}}}, ok=False)
    checks.append('headquarters context rolls up branch pipeline; parent must be an organization')
    assert dup_org
print(json.dumps({'passed': len(checks), 'checks': checks}))
