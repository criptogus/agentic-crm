#!/usr/bin/env python3
"""Aggregate a bounded pilot census and pinned CRM captures; no network or mutations."""
import argparse
from collections import Counter
from datetime import date, datetime, timedelta, timezone
import json
import os
from pathlib import Path
import re
import sys

from evaluate_agents import artifact, integer, name, read_json, require

JOURNEYS = ('lead_to_meeting', 'meeting_to_decision', 'won_to_followup')


def day(value):
    require(isinstance(value, str) and re.fullmatch(r'\d{4}-\d{2}-\d{2}', value), 'date must be YYYY-MM-DD')
    return date.fromisoformat(value)


def instant(value):
    require(isinstance(value, str) and len(value) <= 40 and 'T' in value, 'timestamp required')
    require(re.fullmatch(r'\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d{1,9})?(?:Z|[+-]\d{2}:\d{2})', value), 'RFC3339 timestamp required')
    if not value.endswith('Z'):
        require(int(value[-5:-3]) <= 23 and int(value[-2:]) <= 59, 'invalid timezone offset')
    # Go captures use nanoseconds; Python 3.9 accepts microseconds.
    value = re.sub(r'\.(\d+)', lambda m: '.' + m[1][:6].ljust(6, '0'), value)
    parsed = datetime.fromisoformat(value.replace('Z', '+00:00'))
    require(parsed.tzinfo is not None, 'timestamp timezone required')
    return parsed.astimezone(timezone.utc)


def optional_count(row, key):
    require(key in row and (row[key] is None or integer(row[key])), 'invalid or missing ' + key)
    return row[key]


def aggregate(rows):
    total = len(rows)
    counts = Counter(r['outcome'] for r in rows)
    completed = sum(r['outcome'] in ('fulfilled_on_time', 'fulfilled_late') for r in rows)
    on_time = sum(r['outcome'] == 'fulfilled_on_time' and r['policy_compliant'] is True for r in rows)
    money = []
    for currency in sorted({r['currency'] for r in rows}):
        group = [r for r in rows if r['currency'] == currency]
        unknown = sum(r['cost_micros'] is None for r in group)
        known = sum(r['cost_micros'] or 0 for r in group)
        verified = sum(r['outcome'] in ('fulfilled_on_time', 'fulfilled_late') and r['policy_compliant'] is True for r in group)
        money.append({'currency': currency, 'known_cost_micros': known, 'unknown_cost_records': unknown,
                      'cost_per_policy_compliant_completion_micros': known / verified if verified and not unknown else None})
    unknown_interventions = sum(r['interventions'] is None for r in rows)
    interventions = sum(r['interventions'] or 0 for r in rows)
    durations = [r['duration_ms'] for r in rows if r['duration_ms'] is not None]
    return {'due_commitments': total, 'outcomes': dict(sorted(counts.items())),
            'policy_compliant_on_time': on_time, 'on_time_fraction_all_due': on_time / total if total else None,
            'completed': completed, 'policy_violations': sum(r['policy_compliant'] is False for r in rows),
            'unknown_policy_records': sum(r['policy_compliant'] is None for r in rows),
            'known_interventions': interventions, 'unknown_intervention_records': unknown_interventions,
            'interventions_per_completion': interventions / completed if completed and not unknown_interventions else None,
            'known_incidents': sum(r['incidents'] or 0 for r in rows),
            'unknown_incident_records': sum(r['incidents'] is None for r in rows),
            'incident_affected_fraction_all_due': sum((r['incidents'] or 0) > 0 for r in rows) / total if total and all(r['incidents'] is not None for r in rows) else None,
            'mean_duration_ms_known': sum(durations) / len(durations) if durations else None,
            'unknown_duration_records': total - len(durations), 'costs': money}


def report(path, ledger=None):
    data, digest = read_json(path)
    require(isinstance(data, dict) and type(data.get('schema_version')) is int and data['schema_version'] == 1, 'unsupported pilot schema')
    require(name(data.get('pilot_id')) and name(data.get('owner_ref')), 'pilot ID and owner reference required')
    require(data.get('kind') in ('fixture', 'host_reported'), 'explicit pilot provenance required')
    start, end = day(data.get('start')), day(data.get('end'))
    require(1 <= (end - start).days <= 28, 'period must contain 1..28 UTC days; end exclusive')
    as_of = instant(data.get('as_of'))
    require(as_of.date() >= start and as_of <= datetime.now(timezone.utc) + timedelta(minutes=5), 'invalid/future as_of')
    require(type(data.get('census_complete')) is bool, 'explicit census completeness required')
    require(name(data.get('census_ref')), 'census evidence reference required')
    entries = data.get('records')
    require(isinstance(entries, list) and len(entries) <= 1000, 'census list of at most 1000 records required')
    rows, excluded_rows, excluded, seen = [], [], Counter(), set()
    for entry in entries:
        require(isinstance(entry, dict) and name(entry.get('id')) and entry['id'] not in seen, 'invalid/duplicate commitment ID')
        seen.add(entry['id'])
        require(entry.get('journey') in JOURNEYS, 'unsupported pilot journey')
        require(type(entry.get('confirmed')) is bool and type(entry.get('actionable')) is bool, 'confirmation and actionability must be explicit')
        if entry['confirmed']:
            require(name(entry.get('confirmation_ref')), 'confirmed record needs a review reference')
        if not entry['actionable']:
            require(name(entry.get('exclusion_ref')), 'non-actionable record needs an exclusion reference')
        capture = artifact(path.parent, entry.get('capture'))
        cm = capture.get('commitment') if isinstance(capture, dict) else None
        require(isinstance(cm, dict) and cm.get('id') == entry['id'], 'capture commitment identity mismatch')
        require(cm.get('state') in ('open', 'fulfilled', 'cancelled'), 'invalid captured commitment state')
        created = instant(cm.get('created_at'))
        require(created <= as_of, 'capture was created after as_of')
        updated = instant(cm.get('updated_at'))
        require(created <= updated <= as_of, 'capture updated outside observation horizon')
        due = day(cm['due']) if cm.get('due') else None
        fulfilled = instant(cm.get('fulfilled_at')) if cm.get('fulfilled_at') else None
        evidence = cm.get('evidence')
        require(isinstance(evidence, list) and 1 <= len(evidence) <= 8, 'capture needs 1..8 evidence objects')
        for proof in evidence:
            require(isinstance(proof, dict) and proof.get('kind') in ('source', 'entity', 'opportunity'), 'invalid evidence kind')
            require(all(isinstance(proof.get(k), str) and 0 < len(proof[k].strip()) <= 500 for k in ('id', 'revision')), 'invalid evidence identity/revision')
            require(isinstance(proof.get('quote'), str) and 0 < len(proof['quote'].strip()) and len(proof['quote'].encode('utf-8')) <= 2000, 'invalid evidence quote')
        if cm['state'] == 'fulfilled':
            require(fulfilled is not None and created <= fulfilled <= updated, 'fulfilled capture needs timestamp and evidence')
        else:
            require(fulfilled is None, 'nonfulfilled capture carries fulfillment timestamp')
        reason = ('unconfirmed' if not entry['confirmed'] else 'not_actionable' if not entry['actionable'] else
                  'missing_due_date' if due is None else 'outside_period' if not start <= due < end else None)
        # Validate all metadata even for excluded records; exclusions cannot hide malformed input.
        require(entry.get('policy_compliant') is None or type(entry['policy_compliant']) is bool, 'policy assessment must be boolean or null')
        require('policy_compliant' in entry, 'explicit policy assessment required')
        if entry['policy_compliant'] is not None:
            require(name(entry.get('policy_review_ref')), 'policy assessment needs a review reference')
        metrics = {k: optional_count(entry, k) for k in ('interventions', 'incidents', 'duration_ms', 'cost_micros')}
        require(isinstance(entry.get('currency'), str) and re.fullmatch(r'[A-Z]{3}', entry['currency']), 'currency required; currencies are not combined')
        if ledger is not None:
            ledger[entry['id']] = dict(eligible=reason is None, journey=entry['journey'],
                currency=entry['currency'], due=due, created=created, updated=updated, fulfilled=fulfilled,
                state=cm['state'], confirmed=entry['confirmed'], actionable=entry['actionable'],
                policy_compliant=entry['policy_compliant'], **metrics)
        if reason:
            excluded[reason] += 1
            excluded_rows.append(dict(outcome='excluded', policy_compliant=entry['policy_compliant'], currency=entry['currency'], **metrics))
            continue
        outcome = ('fulfilled_on_time' if fulfilled.date() <= due else 'fulfilled_late') if fulfilled else 'cancelled' if cm['state'] == 'cancelled' else 'unknown_overdue' if due < as_of.date() else 'pending_not_due'
        rows.append(dict(id=entry['id'], journey=entry['journey'], due=due.isoformat(), outcome=outcome,
                         policy_compliant=entry['policy_compliant'], currency=entry['currency'], **metrics))
    weeks = []
    cursor = start
    while cursor < end:
        boundary = min(cursor + timedelta(days=7), end)
        subset = [r for r in rows if cursor.isoformat() <= r['due'] < boundary.isoformat()]
        weeks.append({'start': cursor.isoformat(), 'end': boundary.isoformat(), 'period_closed': boundary <= as_of.date(), **aggregate(subset)})
        cursor = boundary
    summary = aggregate(rows)
    all_rows = rows + excluded_rows
    exclusion_metrics = aggregate(excluded_rows)
    exclusion_metrics = {k: v for k, v in exclusion_metrics.items() if k.startswith(('known_', 'unknown_', 'mean_')) or k in ('policy_violations', 'costs')}
    for cost in exclusion_metrics['costs']:
        cost.pop('cost_per_policy_compliant_completion_micros')
    exclusion_metrics['records'] = len(excluded_rows)
    gaps = []
    if not data['census_complete']: gaps.append('incomplete_census')
    if as_of.date() < end: gaps.append('period_not_closed')
    if not rows: gaps.append('no_confirmed_actionable_due_commitments')
    if excluded['missing_due_date']: gaps.append('confirmed_actionable_records_missing_due_date')
    if any(r['outcome'] in ('unknown_overdue', 'pending_not_due') for r in rows): gaps.append('unresolved_outcomes')
    if any(r['policy_compliant'] is None for r in all_rows): gaps.append('unknown_policy')
    if any(r[k] is None for r in all_rows for k in ('interventions', 'incidents', 'duration_ms', 'cost_micros')): gaps.append('incomplete_metrics')
    if any(r['policy_compliant'] is False or (r['incidents'] or 0) > 0 for r in all_rows): gaps.append('incidents_or_policy_violations')
    status = 'synthetic_only' if data['kind'] == 'fixture' else 'incomplete_or_attention' if gaps else 'reported_period_complete'
    result = {'schema_version': 1, 'pilot_id': data['pilot_id'], 'kind': data['kind'], 'input_sha256': digest,
            'status': status, 'start': start.isoformat(), 'end': end.isoformat(), 'as_of': as_of.isoformat(),
            'census_complete_reported': data['census_complete'], 'input_records': len(entries), 'exclusions': dict(sorted(excluded.items())),
            'summary': summary, 'excluded_operational_metrics': exclusion_metrics, 'weeks': weeks, 'journeys': {j: aggregate([r for r in rows if r['journey'] == j]) for j in JOURNEYS},
            'gaps': gaps, 'definitions': {'denominator': 'All reported confirmed actionable commitments due in [start,end), including later cancellations and unknown outcomes.',
            'numerator': 'Fulfilled on or before the due UTC date with captured evidence and a reported compliant policy review.',
            'duration': 'Host-reported task duration, not inferred from tool-call counts.',
            'cost': 'All known costs in the due cohort, including failed/cancelled/unknown work; separate currencies; unknown cost suppresses cost per completion.'},
            'limitations': ['Hashes establish captured artifact integrity, not truth, source freshness, census completeness or independent human/provider confirmation.',
                           'Confirmation, actionability, policy review, incidents, interventions and costs are host-reported. A report does not authorize actions.',
                           'This is a due-date cohort report, not a cash-spend calendar, funnel conversion rate, four-week acceptance or causal evaluation.',
                           'No sources, models or providers are called. Raw descriptions, quotes, receipts and review references are omitted from output.']}
    if not entries:
        result.update({
            'status': 'semana_vazia',
            'records': [],
            'total': 0,
            'journey_totals': {j: 0 for j in JOURNEYS},
            'census_timestamp': data['as_of'],
            'census_complete': data['census_complete'],
            'pending_review': not data['census_complete'],
            'summary_text': EMPTY_SUMMARY,
            'consecutive_empty_weeks': 1 if (as_of.date() - start).days < 7 else None,
            'lacunas': [{'code': 'no_commitments_recorded',
                         'description': 'O censo não contém compromissos registrados; o piloto não tem dados para medir.'}]})
    return result


EMPTY_SUMMARY = 'Semana sem compromissos no escopo; nenhuma jornada com registro.'


def context_text(value, maximum=1000):
    return (isinstance(value, str) and 0 < len(value.strip()) and len(value) <= maximum
            and not any(ord(c) < 32 or ord(c) == 127 or c in '\u2028\u2029' for c in value))


def add_empty_context(result, context_path):
    require(result.get('status') == 'semana_vazia' and result.get('records') == [],
            'empty context requires an empty census')
    context, digest = read_json(Path(context_path))
    require(isinstance(context, dict) and set(context) == {'pilot_id', 'as_of', 'consecutive_empty_weeks', 'lacunas'},
            'invalid empty context')
    require(context['pilot_id'] == result['pilot_id'] and
            instant(context['as_of']) == instant(result['census_timestamp']), 'empty context does not match census')
    weeks = context['consecutive_empty_weeks']
    require(integer(weeks, 1000) and weeks >= 1, 'invalid consecutive empty weeks')
    gaps = context['lacunas']
    require(isinstance(gaps, list) and 1 <= len(gaps) <= 20, 'invalid empty context gaps')
    for gap in gaps:
        require(isinstance(gap, dict) and {'code', 'description'} <= set(gap) <=
                {'code', 'description', 'observed_leads', 'next_action'}, 'invalid empty context gap')
        require(name(gap['code']) and context_text(gap['description']), 'invalid empty context gap text')
        if 'next_action' in gap:
            require(context_text(gap['next_action']), 'invalid next action')
        if 'observed_leads' in gap:
            leads = gap['observed_leads']
            require(isinstance(leads, list) and len(leads) <= 100 and
                    all(context_text(lead, 200) for lead in leads), 'invalid observed leads')
    result['consecutive_empty_weeks'] = weeks
    result['lacunas'] = gaps
    result['empty_context_sha256'] = digest
    return result


def render_text(result):
    local = instant(result['as_of']).astimezone(timezone(timedelta(hours=-3)))
    if result.get('status') != 'semana_vazia':
        return '\n'.join([
            'Relatório do piloto com %d compromissos no escopo.' % result['summary']['due_commitments'],
            'Censo: %s BRT.' % local.strftime('%d/%m/%Y %H:%M:%S')])
    lines = [result['summary_text'],
             'Censo: %s BRT.' % local.strftime('%d/%m/%Y %H:%M:%S'),
             'Total de compromissos: %d.' % result['total']]
    for journey in JOURNEYS:
        lines.append('- %s: %d' % (journey, result['journey_totals'][journey]))
    if result['pending_review']:
        lines.append('Revisão: Aguardando revisão do censo pela supervisão. Relatório provisório.')
    else:
        lines.append('Revisão: Censo revisado e completo.')
    weeks = result['consecutive_empty_weeks']
    if weeks is None:
        lines.append('Semanas vazias consecutivas: não informado.')
    else:
        lines.append('Semanas vazias consecutivas: %d.' % weeks)
    for gap in result['lacunas']:
        lines.append('Lacuna: ' + gap['description'])
        if gap.get('observed_leads'):
            lines.append('Leads observados no período: ' + ', '.join(gap['observed_leads']) + '.')
        if gap.get('next_action'):
            lines.append('Próxima ação: ' + gap['next_action'])
    if result['kind'] == 'fixture':
        lines.append('Dados sintéticos; não representam uma operação real.')
    return '\n'.join(lines)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--input', type=Path, required=True)
    parser.add_argument('--output', type=Path, required=True)
    parser.add_argument('--empty-context', type=Path, help='private context for an empty census')
    parser.add_argument('--text', action='store_true', help='print the report as Portuguese text')
    args = parser.parse_args()
    try:
        result = report(args.input)
        if args.empty_context is not None:
            add_empty_context(result, args.empty_context)
        rendered = render_text(result) if args.text else None
        fd = os.open(args.output, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
        with os.fdopen(fd, 'w') as stream:
            json.dump(result, stream, indent=2)
            stream.write('\n')
        if args.text:
            print(rendered)
        else:
            print(json.dumps({'status': result['status'], 'input_records': result['input_records'], 'due_commitments': result['summary']['due_commitments'], 'gaps': result['gaps']}))
        if result['status'] == 'semana_vazia' and result['kind'] == 'host_reported':
            return 0
        return 0 if result['status'] == 'reported_period_complete' else 2
    except (ValueError, TypeError, KeyError, OSError, OverflowError, AttributeError):
        print(json.dumps({'error': 'invalid_pilot_input_or_output'}), file=sys.stderr)
        return 1


if __name__ == '__main__':
    sys.exit(main())
