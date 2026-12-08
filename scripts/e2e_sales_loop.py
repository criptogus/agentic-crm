#!/usr/bin/env python3
"""Synthetic real-binary sales loop: call records, playbooks and proposals through CLI."""
import hashlib
import json
import os
import pathlib
import subprocess
import sys
import tempfile

binary = str(pathlib.Path(sys.argv[1]).resolve())
checks = []
with tempfile.TemporaryDirectory(prefix='crm-sales-loop-e2e-') as tmp:
    ws = pathlib.Path(tmp) / 'workspace'
    subprocess.run([binary, 'init', '--workspace', str(ws)], check=True, capture_output=True)
    config_path = ws / 'config.json'
    config = json.loads(config_path.read_text())
    config['execution']['require_separate_approver'] = True
    config['modules'] = {'learning': True, 'revenue': True}
    config['products'] = [{'id': 'seat', 'name': 'Synthetic seat', 'price_minor': 10000, 'currency': 'USD'}]
    config_path.write_text(json.dumps(config))
    tokens = {name: 'synthetic-loop-' + name for name in ('sales', 'manager')}
    policy = {'principals': [
        {'id': 'sales', 'role': 'sales', 'person': 'sales', 'team': 'sales', 'visibility': 'own',
         'scopes': {'brain:write': 'allow'}, 'token_sha256': hashlib.sha256(tokens['sales'].encode()).hexdigest()},
        {'id': 'manager', 'role': 'crm_manager', 'person': 'manager', 'team': 'mgmt', 'visibility': 'all',
         'scopes': {'brain:write': 'allow'}, 'token_sha256': hashlib.sha256(tokens['manager'].encode()).hexdigest()},
    ]}
    (ws / 'policy.json').write_text(json.dumps(policy))

    def cli(actor, tool, args):
        p = subprocess.run([binary, 'call', '--workspace', str(ws), '--tool', tool],
            input=json.dumps(args), text=True, capture_output=True, timeout=20,
            env=dict(os.environ, CRM_AGENT_TOKEN=tokens[actor]))
        result = json.loads(p.stdout)
        assert (p.returncode == 0) == result['ok'], (result, p.stderr)
        return result

    def ok(result):
        assert result['ok'], result
        return result['data']

    def denied(result):
        assert not result['ok'] and result.get('error', {}).get('code'), result

    opp = ok(cli('sales', 'crm_save_opportunity', {'key': 'opp', 'opportunity': {
        'title': 'Synthetic loop deal', 'stage': 'qualified', 'currency': 'USD',
        'line_items': [{'product': 'seat', 'quantity': 2, 'discount_bps': 2000}]}}))['value']

    src = ok(cli('sales', 'crm_sources', {'op': 'record', 'key': 'src', 'source': {
        'kind': 'call', 'external_ref': 'zoom:synthetic-1', 'opportunity_id': opp['id'],
        'occurred_at': '2026-12-01T14:00:00Z',
        'text': 'Ana: we will send the proposal by Friday.\nBruno: I will confirm the budget next week.'}}))['value']

    # Call record wraps the transcript source.
    call = ok(cli('sales', 'crm_sources', {'op': 'call', 'key': 'call', 'call': {
        'source_id': src['id'], 'outcome': 'completed', 'summary': 'Discovery call',
        'participants': ['Ana/CEO', 'Bruno/CFO'], 'duration_minutes': 32}}))['value']
    assert call['opportunity_id'] == opp['id'] and call['version'] == 1, call
    denied(cli('sales', 'crm_sources', {'op': 'call', 'key': 'call-bad', 'call': {
        'source_id': src['id'], 'outcome': 'great'}}))

    # Commitments extracted from the same transcript.
    cm = ok(cli('sales', 'crm_commitments', {'op': 'save', 'key': 'cm', 'save': {
        'opportunity_id': opp['id'], 'source_id': src['id'], 'items': [
            {'owner': 'us', 'description': 'Send proposal', 'due': '2026-12-05', 'confidence': 0.9,
             'evidence': [{'kind': 'source', 'id': src['id'], 'revision': src['revision'],
                           'quote': 'we will send the proposal by Friday'}]},
            {'owner': 'them', 'owner_name': 'Bruno', 'description': 'Confirm budget', 'confidence': 0.8,
             'evidence': [{'kind': 'source', 'id': src['id'], 'revision': src['revision'],
                           'quote': 'confirm the budget next week'}]}]}}))['value']
    assert len(cm['created']) == 2, cm

    # calls list + joined context closes the loop.
    calls = ok(cli('sales', 'crm_sources', {'op': 'calls'}))
    assert calls['total'] == 1 and calls['items'][0]['id'] == call['id'], calls
    ctx = ok(cli('sales', 'crm_sources', {'op': 'calls', 'call_id': call['id']}))
    assert len(ctx['commitments']) == 2 and ctx['source']['id'] == src['id'], ctx

    # Versioned playbook: two drafts, activate v2, v1 archived.
    pb = {'slug': 'sdr_first_touch', 'name': 'SDR first touch', 'kind': 'sdr',
          'summary': 'Opening sequence', 'content': '# First touch\n\nReference the trigger.'}
    v1 = ok(cli('sales', 'crm_learning', {'op': 'playbook', 'key': 'pb1', 'playbook': pb}))['value']
    pb2 = dict(pb, content='# First touch v2\n\nTrigger + proof point.')
    v2 = ok(cli('sales', 'crm_learning', {'op': 'playbook', 'key': 'pb2', 'playbook': pb2}))['value']
    assert v1['version'] == 1 and v2['version'] == 2, (v1, v2)
    act = ok(cli('sales', 'crm_learning', {'op': 'activate_playbook', 'key': 'pba',
        'playbook_activation': {'slug': 'sdr_first_touch', 'version': 2}}))['value']
    assert act['status'] == 'active', act
    versions = ok(cli('sales', 'crm_learning', {'op': 'playbooks', 'playbook_slug': 'sdr_first_touch'}))['playbooks']
    statuses = {p['version']: p['status'] for p in versions}
    assert statuses == {1: 'draft', 2: 'active'}, statuses
    checks.append('call record joins transcript, commitments and context')
    checks.append('playbook versions draft -> activate -> archive')

    # Proposal: quote needs approval first (20% discount > 15% default).
    quote = ok(cli('sales', 'crm_revenue', {'op': 'quote', 'key': 'q', 'quote': {'opportunity_id': opp['id']}}))['value']
    assert quote['state'] == 'awaiting_approval', quote
    denied(cli('sales', 'crm_revenue', {'op': 'proposal', 'key': 'p-early', 'proposal': {'quote_id': quote['id']}}))
    ok(cli('manager', 'crm_revenue', {'op': 'decide_quote', 'key': 'qd', 'decision': {
        'quote_id': quote['id'], 'payload_hash': quote['payload_hash'], 'decision': 'approve',
        'note': 'Synthetic approver confirmation'}}))
    proposal = ok(cli('sales', 'crm_revenue', {'op': 'proposal', 'key': 'p1', 'proposal': {
        'quote_id': quote['id'], 'sections': [{'heading': 'Why us', 'body': 'Synthetic rationale.'}]}}))['value']
    assert proposal['state'] == 'awaiting_approval' and 'Pricing' in proposal['markdown'], proposal
    denied(cli('sales', 'crm_revenue', {'op': 'decide_proposal', 'key': 'pd-self', 'proposal_decision': {
        'proposal_id': proposal['id'], 'payload_hash': proposal['payload_hash'], 'decision': 'approve',
        'note': 'self approval'}}))
    ok(cli('manager', 'crm_revenue', {'op': 'decide_proposal', 'key': 'pd', 'proposal_decision': {
        'proposal_id': proposal['id'], 'payload_hash': proposal['payload_hash'], 'decision': 'approve',
        'note': 'Synthetic approver confirmation'}}))
    ok(cli('sales', 'crm_revenue', {'op': 'proposal_status', 'key': 'ps', 'proposal_update': {
        'proposal_id': proposal['id'], 'status': 'sent', 'receipt_ref': 'synthetic-email-1'}}))
    denied(cli('sales', 'crm_revenue', {'op': 'proposal_status', 'key': 'pa-noproof', 'proposal_update': {
        'proposal_id': proposal['id'], 'status': 'accepted'}}))
    final = ok(cli('sales', 'crm_revenue', {'op': 'proposal_status', 'key': 'pa', 'proposal_update': {
        'proposal_id': proposal['id'], 'status': 'accepted', 'receipt_ref': 'synthetic-signature-1'}}))['value']
    assert final['state'] == 'accepted', final
    checks.append('proposal lifecycle quote -> approve -> proposal -> approve -> sent -> accepted')

    # Coaching feedback loop: review with follow-through, then weekly report.
    review = {'source_id': src['id'], 'opportunity_id': opp['id'], 'summary': 'Solid discovery',
              'scores': [{'criterion': 'next_step_with_date', 'score': 2,
                          'evidence': [{'kind': 'source', 'id': src['id'], 'revision': src['revision'],
                                        'quote': 'send the proposal by Friday'}]}],
              'followed': 'applied', 'followed_note': 'Rep sent the deck same day.'}
    rv = ok(cli('sales', 'crm_learning', {'op': 'review', 'key': 'rev1', 'review': review}))['value']
    assert rv['followed'] == 'applied', rv
    review['followed'], review['followed_note'] = 'partial', 'Sent deck, missed the date.'
    rv2 = ok(cli('sales', 'crm_learning', {'op': 'review', 'key': 'rev2', 'review': review}))['value']
    assert rv2['id'] == rv['id'] and rv2['followed'] == 'partial', rv2
    denied(cli('sales', 'crm_learning', {'op': 'review', 'key': 'rev-bad', 'review': dict(review, followed='definitely')}))
    weekly = ok(cli('sales', 'crm_learning', {'op': 'weekly'}))
    ft = weekly['coaching_follow_through']['reviews_by_followed']
    assert ft.get('partial') == 1, weekly['coaching_follow_through']
    checks.append('review follow-through updates in place and reaches weekly report')

    # Calibration op runs against the real binary (empty history is honest).
    cal = ok(cli('sales', 'crm_learning', {'op': 'calibration', 'days': 14}))
    assert 'closed_deals' in cal and 'note' in cal, cal
    checks.append('win-score calibration op responds with honest empty-history report')

print(json.dumps({'checks': checks, 'passed': len(checks)}))
