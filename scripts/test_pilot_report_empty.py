#!/usr/bin/env python3
"""Offline synthetic tests for empty and populated pilot reports."""
import copy
import hashlib
import json
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest

sys.dont_write_bytecode = True
SCRIPTS = Path(__file__).resolve().parent
sys.path.insert(0, str(SCRIPTS))
from pilot_report import report  # noqa: E402
from strategy_review import pilot  # noqa: E402

JOURNEYS = ('lead_to_meeting', 'meeting_to_decision', 'won_to_followup')


class PilotReportTests(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory(prefix='pilot-report-test-')
        self.addCleanup(self.tmp.cleanup)
        self.root = Path(self.tmp.name)
        self.serial = 0
        self.empty = {
            'schema_version': 1, 'pilot_id': 'synthetic-pilot', 'owner_ref': 'synthetic-owner',
            'kind': 'host_reported', 'start': '2020-01-01', 'end': '2020-01-29',
            'as_of': '2020-01-21T19:48:02Z', 'census_complete': True,
            'census_ref': 'synthetic-census', 'records': []}

    def save(self, data):
        self.serial += 1
        path = self.root / f'input-{self.serial}.json'
        path.write_text(json.dumps(data), encoding='utf-8')
        return path

    def cli(self, data, *extra):
        src = self.save(data)
        out = self.root / f'output-{self.serial}.json'
        p = subprocess.run([sys.executable, '-B', str(SCRIPTS / 'pilot_report.py'),
                            '--input', str(src), '--output', str(out), *extra],
                           text=True, capture_output=True, timeout=20)
        result = json.loads(out.read_text()) if out.exists() else None
        return p, result, out

    def populated(self):
        cm = {'id': 'synthetic-commitment', 'state': 'fulfilled', 'due': '2020-01-02',
              'created_at': '2020-01-01T00:00:00Z', 'updated_at': '2020-01-02T12:00:00Z',
              'fulfilled_at': '2020-01-02T12:00:00Z',
              'evidence': [{'kind': 'source', 'id': 'synthetic-source', 'revision': '1',
                            'quote': 'Synthetic commitment fulfilled.'}]}
        raw = json.dumps({'commitment': cm}).encode()
        (self.root / 'capture.json').write_bytes(raw)
        data = copy.deepcopy(self.empty)
        data['as_of'] = '2020-02-01T00:00:00Z'
        data['records'] = [{
            'id': cm['id'], 'journey': 'meeting_to_decision', 'confirmed': True,
            'confirmation_ref': 'synthetic-review', 'actionable': True,
            'capture': {'path': 'capture.json', 'sha256': hashlib.sha256(raw).hexdigest()},
            'policy_compliant': True, 'policy_review_ref': 'synthetic-policy',
            'interventions': 1, 'incidents': 0, 'duration_ms': 30,
            'cost_micros': 100, 'currency': 'USD'}]
        return data

    def context(self):
        return {
            'pilot_id': 'synthetic-pilot', 'as_of': self.empty['as_of'],
            'consecutive_empty_weeks': 3,
            'lacunas': [{
                'code': 'crm_commitments_not_recorded',
                'description': 'O piloto não mede nada porque ninguém registra compromissos em crm_commitments.',
                'observed_leads': ['Lead sintético A', 'Lead sintético B'],
                'next_action': 'Registrar os compromissos reais a partir da próxima semana.'}]}

    def test_empty_reviewed_week(self):
        p, r, out = self.cli(self.empty)
        self.assertEqual(p.returncode, 0, p.stderr)
        self.assertEqual(out.stat().st_mode & 0o777, 0o600)
        self.assertEqual(r['schema_version'], 1)
        self.assertEqual(r['status'], 'semana_vazia')
        self.assertEqual(r['records'], [])
        self.assertEqual(r['total'], 0)
        self.assertEqual(r['input_records'], 0)
        self.assertEqual(r['journey_totals'], {j: 0 for j in JOURNEYS})
        self.assertEqual({j: r['journeys'][j]['due_commitments'] for j in JOURNEYS}, {j: 0 for j in JOURNEYS})
        self.assertEqual(r['census_timestamp'], self.empty['as_of'])
        self.assertIs(r['census_complete'], True)
        self.assertIs(r['census_complete_reported'], True)
        self.assertIs(r['pending_review'], False)
        self.assertEqual(r['summary_text'], 'Semana sem compromissos no escopo; nenhuma jornada com registro.')
        self.assertIsNone(r['summary']['on_time_fraction_all_due'])
        self.assertEqual(len(r['weeks']), 4)
        self.assertTrue(all(w['due_commitments'] == 0 for w in r['weeks']))
        self.assertEqual(r['lacunas'][0]['code'], 'no_commitments_recorded')
        self.assertIsNone(r['consecutive_empty_weeks'])

    def test_empty_pending_review_still_writes_report(self):
        data = dict(self.empty, census_complete=False)
        p, r, _ = self.cli(data, '--text')
        self.assertEqual(p.returncode, 0, p.stderr)
        self.assertEqual(r['status'], 'semana_vazia')
        self.assertIs(r['census_complete'], False)
        self.assertIs(r['pending_review'], True)
        self.assertIn('incomplete_census', r['gaps'])
        self.assertIn('Aguardando revisão', p.stdout)
        self.assertEqual(p.stderr, '')

    def test_context_records_gap_and_consecutive_weeks(self):
        ctx = self.context()
        path = self.save(ctx)
        p, r, _ = self.cli(self.empty, '--empty-context', str(path), '--text')
        self.assertEqual(p.returncode, 0, p.stderr)
        self.assertEqual(r['consecutive_empty_weeks'], 3)
        self.assertEqual(r['lacunas'], ctx['lacunas'])
        self.assertIn('crm_commitments', p.stdout)
        self.assertIn('Lead sintético A', p.stdout)
        self.assertIn('Semanas vazias consecutivas: 3', p.stdout)

    def test_first_week_starts_at_one(self):
        r = report(self.save(dict(self.empty, as_of='2020-01-03T00:00:00Z')))
        self.assertEqual(r['consecutive_empty_weeks'], 1)

    def test_nonempty_regression(self):
        data = self.populated()
        p, r, _ = self.cli(data)
        self.assertEqual(p.returncode, 0, p.stderr)
        self.assertEqual(r['status'], 'reported_period_complete')
        self.assertEqual(r['input_records'], 1)
        self.assertEqual(r['summary']['due_commitments'], 1)
        self.assertEqual(r['summary']['outcomes'], {'fulfilled_on_time': 1})
        self.assertEqual(r['summary']['on_time_fraction_all_due'], 1)
        self.assertEqual(r['journeys']['meeting_to_decision']['due_commitments'], 1)
        self.assertEqual(r['gaps'], [])
        expected = {'schema_version', 'pilot_id', 'kind', 'input_sha256', 'status', 'start', 'end',
                    'as_of', 'census_complete_reported', 'input_records', 'exclusions', 'summary',
                    'excluded_operational_metrics', 'weeks', 'journeys', 'gaps', 'definitions', 'limitations'}
        self.assertEqual(set(r), expected)
        empty = report(self.save(self.empty))
        self.assertTrue(set(r) <= set(empty))
        for key in expected - {'status', 'summary', 'weeks', 'journeys'}:
            self.assertIsInstance(empty[key], type(r[key]), key)
        self.assertEqual(set(empty['summary']), set(r['summary']))
        self.assertEqual(set(empty['journeys']), set(r['journeys']))
        self.assertEqual(set(empty['weeks'][0]), set(r['weeks'][0]))
        pending = self.cli(dict(data, census_complete=False))
        self.assertEqual(pending[0].returncode, 2)
        self.assertEqual(pending[1]['status'], 'incomplete_or_attention')

    def test_nonempty_excluded_records_keep_existing_behavior(self):
        data = self.populated()
        data['records'][0]['confirmed'] = False
        p, r, _ = self.cli(data)
        self.assertEqual(p.returncode, 2)
        self.assertEqual(r['status'], 'incomplete_or_attention')
        self.assertEqual(r['exclusions'], {'unconfirmed': 1})

    def test_empty_fixture_remains_synthetic(self):
        p, r, _ = self.cli(dict(self.empty, kind='fixture'))
        self.assertEqual(p.returncode, 2)
        self.assertEqual(r['kind'], 'fixture')
        self.assertEqual(r['status'], 'semana_vazia')

    def test_empty_report_does_not_pass_final_review(self):
        data = dict(self.empty, as_of='2020-02-01T00:00:00Z')
        r = pilot(self.save(data))
        self.assertIs(r['ready_for_human_review'], False)

    def test_invalid_inputs_still_fail(self):
        cases = [dict(self.empty, records=None), dict(self.empty, records={}),
                 dict(self.empty, census_complete='true'), dict(self.empty, records=[{}])]
        missing = copy.deepcopy(self.empty)
        del missing['records']
        cases.append(missing)
        for data in cases:
            with self.subTest(data=data):
                p, r, _ = self.cli(data)
                self.assertEqual(p.returncode, 1)
                self.assertIsNone(r)

    def test_invalid_or_stale_context_fails(self):
        for change in (
            {'pilot_id': 'another-pilot'}, {'as_of': '2020-01-20T19:48:02Z'},
            {'consecutive_empty_weeks': 0}, {'consecutive_empty_weeks': True},
            {'lacunas': []}, {'lacunas': ['text']},
            {'lacunas': [{'code': 'x', 'description': 'two' + chr(10) + 'lines'}]},
            {'unexpected': 1}):
            with self.subTest(change=change):
                ctx = dict(self.context(), **change)
                p, r, _ = self.cli(self.empty, '--empty-context', str(self.save(ctx)))
                self.assertEqual(p.returncode, 1)
                self.assertIsNone(r)
        p, r, _ = self.cli(self.populated(), '--empty-context', str(self.save(self.context())))
        self.assertEqual(p.returncode, 1)
        self.assertIsNone(r)

    def test_existing_output_is_not_overwritten(self):
        src = self.save(self.empty)
        out = self.root / 'existing.json'
        out.write_text('preserve')
        p = subprocess.run([sys.executable, '-B', str(SCRIPTS / 'pilot_report.py'),
                            '--input', str(src), '--output', str(out)], capture_output=True, text=True)
        self.assertEqual(p.returncode, 1)
        self.assertEqual(out.read_text(), 'preserve')


if __name__ == '__main__':
    unittest.main()
