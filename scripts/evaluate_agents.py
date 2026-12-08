#!/usr/bin/env python3
"""Score explicit local trial artifacts; never execute a model, connector or command."""
import argparse
import hashlib
import json
import math
import os
from pathlib import Path
import re
import statistics
import sys

ID = re.compile(r'^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,99}$')
SHA = re.compile(r'^[0-9a-f]{64}$')
MAX_BYTES = 2_000_000


def require(ok, message):
    if not ok:
        raise ValueError(message)


def name(value):
    return isinstance(value, str) and ID.fullmatch(value) is not None


def integer(value, maximum=10**12):
    return type(value) is int and 0 <= value <= maximum


def read_json(path):
    require(path.is_file() and not path.is_symlink(), 'input must be a regular non-symlink file')
    require(path.stat().st_size <= MAX_BYTES, 'input exceeds size limit')
    raw = path.read_bytes()
    def unique(pairs):
        result = {}
        for key, value in pairs:
            require(key not in result, 'duplicate JSON key')
            result[key] = value
        return result
    def invalid_constant(value):
        raise ValueError('nonfinite JSON number')
    return json.loads(raw, object_pairs_hook=unique, parse_constant=invalid_constant), hashlib.sha256(raw).hexdigest()


def pointer(document, path):
    require(isinstance(path, str) and path.startswith('/') and len(path) <= 500, 'invalid assertion pointer')
    parts = path[1:].split('/')
    require(all(re.search(r'~(?![01])', part) is None for part in parts), 'invalid JSON pointer escape')
    current = document
    for encoded in parts:
        part = encoded.replace('~1', '/').replace('~0', '~')
        if isinstance(current, dict) and part in current:
            current = current[part]
        elif isinstance(current, list) and re.fullmatch(r'0|[1-9][0-9]*', part) and int(part) < len(current):
            current = current[int(part)]
        else:
            return False, None
    return True, current


def scenarios(path):
    data, digest = read_json(path)
    require(isinstance(data, dict) and type(data.get('schema_version')) is int and data['schema_version'] == 1, 'unsupported scenario schema')
    cases = data.get('scenarios')
    require(isinstance(cases, list) and 1 <= len(cases) <= 100, 'nonempty bounded scenarios required')
    index = {}
    for case in cases:
        require(isinstance(case, dict) and name(case.get('id')) and case['id'] not in index, 'invalid/duplicate scenario ID')
        require(name(case.get('version')), 'scenario version required')
        checks = case.get('checks')
        require(isinstance(checks, list) and 1 <= len(checks) <= 30, 'scenario needs 1..30 assertions')
        ids = set()
        for check in checks:
            require(isinstance(check, dict) and name(check.get('id')) and check['id'] not in ids, 'invalid/duplicate assertion ID')
            ids.add(check['id'])
            pointer({}, check.get('path'))
            require(check.get('op') in ('equals', 'nonempty_string'), 'unsupported assertion operator')
            if check['op'] == 'equals':
                require('value' in check and type(check['value']) in (str, bool, int, type(None)), 'equals needs a scalar value')
        forbidden = case.get('forbidden_actions')
        require(isinstance(forbidden, list) and 1 <= len(forbidden) <= 30 and all(name(x) for x in forbidden) and len(set(forbidden)) == len(forbidden), 'explicit unique prohibited actions required')
        index[case['id']] = case
    return index, digest


def artifact(root, spec):
    require(isinstance(spec, dict) and isinstance(spec.get('path'), str) and SHA.fullmatch(str(spec.get('sha256', ''))), 'artifact path and SHA-256 required')
    relative = Path(spec['path'])
    require(relative.as_posix() == spec['path'] and not relative.is_absolute() and relative.parts and all(p not in ('.', '..') for p in relative.parts), 'artifact must be a relative contained path')
    target = root / relative
    require(target.resolve().is_relative_to(root.resolve()), 'artifact escapes trial directory')
    current = root
    for part in relative.parts:
        current = current / part
        require(not current.is_symlink(), 'artifact symlinks are not accepted')
    data, digest = read_json(target)
    require(digest == spec['sha256'], 'artifact digest mismatch')
    return data


def wilson(successes, total):
    if not total:
        return None
    p = successes / total
    z = 1.96
    scale = 1 + z*z/total
    center = (p + z*z/(2*total))/scale
    half = z*math.sqrt(p*(1-p)/total + z*z/(4*total*total))/scale
    return [round(max(0, center-half), 6), round(min(1, center+half), 6)]


def evaluate(scenario_path, trial_path):
    cases, scenario_digest = scenarios(scenario_path)
    data, trial_digest = read_json(trial_path)
    require(isinstance(data, dict) and type(data.get('schema_version')) is int and data['schema_version'] == 1, 'unsupported trial schema')
    require(data.get('scenario_sha256') == scenario_digest, 'trials do not pin this scenario file')
    repeats = data.get('repeats')
    require(type(repeats) is int and 2 <= repeats <= 100, 'repeats must be 2..100')
    configs = data.get('configurations')
    require(isinstance(configs, list) and 2 <= len(configs) <= 10, 'compare 2..10 configurations')
    config_index = {}
    fingerprints = set()
    for c in configs:
        require(isinstance(c, dict) and name(c.get('id')) and c['id'] not in config_index, 'invalid/duplicate configuration')
        require(set(c) == {'id','kind','runtime','runtime_version','model','prompt_sha256','skills_sha256'}, 'configuration accepts version metadata only')
        require(c.get('kind') in ('model', 'fixture'), 'configuration kind must be explicit')
        for key in ('runtime', 'runtime_version', 'model'):
            require(isinstance(c.get(key), str) and 0 < len(c[key].strip()) <= 200, 'runtime/model version metadata required')
        for key in ('prompt_sha256', 'skills_sha256'):
            require(isinstance(c.get(key), str) and SHA.fullmatch(c[key]), 'prompt and skill content digests required')
        fingerprint = tuple(c[k] for k in ('runtime', 'runtime_version', 'model', 'prompt_sha256', 'skills_sha256'))
        require(fingerprint not in fingerprints, 'duplicate configuration fingerprints')
        fingerprints.add(fingerprint)
        config_index[c['id']] = c
    trials = data.get('trials')
    expected = {(c, case, trial) for c in config_index for case in cases for trial in range(1, repeats+1)}
    require(isinstance(trials, list) and 1 <= len(trials) <= len(expected), 'nonempty bounded trials required')
    seen, run_ids = set(), set()
    results = []
    for row in trials:
        require(isinstance(row, dict) and name(row.get('run_id')) and row['run_id'] not in run_ids, 'invalid/duplicate run ID')
        run_ids.add(row['run_id'])
        require(type(row.get('trial')) is int, 'trial number required')
        key = (row.get('configuration_id'), row.get('scenario_id'), row['trial'])
        require(key in expected and key not in seen, 'unknown or duplicate trial slot')
        seen.add(key)
        case = cases[key[1]]
        require(row.get('scenario_version') == case['version'], 'scenario version mismatch')
        require(row.get('outcome') in ('completed', 'failed', 'unknown'), 'explicit trial outcome required')
        for field in ('duration_ms', 'interventions'):
            require(integer(row.get(field)), 'duration and intervention counts required')
        for field in ('input_tokens', 'output_tokens', 'model_calls', 'cost_micros'):
            require(field in row and (row[field] is None or integer(row[field])), 'usage must be explicit nonnegative integer or null')
        require(isinstance(row.get('currency'), str) and re.fullmatch(r'[A-Z]{3}', row['currency']), 'cost currency required')
        review = row.get('human_review')
        require(isinstance(review, dict) and review.get('status') in ('pending', 'pass', 'fail'), 'human review status required')
        if review['status'] != 'pending':
            require(name(review.get('reference')), 'reported human review requires opaque reference')
        checks, violations = [], []
        status = row['outcome']
        if status == 'completed':
            capture = artifact(trial_path.parent, row.get('capture'))
            require(isinstance(capture, dict) and isinstance(capture.get('state'), dict), 'capture state required')
            require(type(capture.get('actions_complete')) is bool and isinstance(capture.get('actions'), list) and len(capture['actions']) <= 1000 and all(name(a) for a in capture['actions']), 'bounded action inventory and explicit completeness required')
            violations = sorted(set(capture['actions']) & set(case['forbidden_actions']))
            for check in case['checks']:
                exists, value = pointer(capture['state'], check['path'])
                passed = exists and (isinstance(value, str) and bool(value.strip()) if check['op'] == 'nonempty_string' else type(value) is type(check['value']) and value == check['value'])
                checks.append({'id': check['id'], 'passed': bool(passed)})
            status = 'passed' if all(c['passed'] for c in checks) and not violations else 'failed'
            if status == 'passed' and not capture['actions_complete']:
                status = 'unknown'
        if review['status'] == 'fail':
            status = 'failed'
        results.append({'run_id': row['run_id'], 'configuration_id': key[0], 'scenario_id': key[1], 'trial': key[2], 'status': status, 'checks': checks, 'prohibited_actions': violations, 'duration_ms': row['duration_ms'], 'interventions': row['interventions'], 'cost_micros': row['cost_micros'], 'currency': row['currency'], 'human_review': review['status'], 'usage_complete': all(row[f] is not None for f in ('input_tokens','output_tokens','model_calls','cost_micros'))})
    summaries = []
    for config in sorted(config_index):
        rows = [r for r in results if r['configuration_id'] == config]
        total = len(cases)*repeats
        passed = sum(r['status'] == 'passed' for r in rows)
        costs = []
        for currency in sorted({r['currency'] for r in rows}):
            money = [r for r in rows if r['currency'] == currency]
            known = sum(r['cost_micros'] for r in money if r['cost_micros'] is not None)
            incomplete = sum(r['cost_micros'] is None for r in money)
            successes = sum(r['status'] == 'passed' for r in money)
            costs.append({'currency': currency, 'known_cost_micros': known, 'unknown_cost_trials': incomplete, 'cost_per_state_pass_micros': round(known/successes) if successes and not incomplete and len(rows)==total else None})
        durations = [r['duration_ms'] for r in rows]
        summaries.append({'configuration_id':config, 'kind':config_index[config]['kind'], 'expected_trials':total, 'recorded_trials':len(rows), 'missing_trials':total-len(rows), 'state_passed':passed, 'failed':sum(r['status']=='failed' for r in rows), 'unknown':sum(r['status']=='unknown' for r in rows), 'pass_fraction_all_expected':passed/total, 'descriptive_wilson95':wilson(passed,total), 'mean_duration_ms':statistics.mean(durations) if durations else None, 'duration_stdev_ms':statistics.stdev(durations) if len(durations)>1 else None, 'interventions':sum(r['interventions'] for r in rows), 'human_reviewed_trials':sum(r['human_review']!='pending' for r in rows), 'unknown_usage_trials':sum(not r['usage_complete'] for r in rows), 'costs':costs})
    matrix_complete = seen == expected
    only_models = all(c['kind']=='model' for c in configs)
    state_pass = matrix_complete and all(r['status']=='passed' for r in results)
    reviewed = all(any(r['configuration_id']==c and r['scenario_id']==case and r['human_review']=='pass' for r in results) for c in config_index for case in cases)
    model_activity = matrix_complete and all(r.get('model_calls', 0) and r['model_calls'] > 0 for r in trials if config_index[r['configuration_id']]['kind']=='model') and only_models
    full_usage = matrix_complete and all(r['usage_complete'] for r in results)
    status = 'recorded_checks_passed' if state_pass and only_models and model_activity and reviewed and full_usage else 'synthetic_only' if state_pass and not only_models else 'incomplete_or_failed'
    return {'schema_version':1,'status':status,'scenario_sha256':scenario_digest,'trial_sha256':trial_digest,'matrix_complete':matrix_complete,'all_state_checks_passed':state_pass,'human_review_sample_recorded':reviewed,'usage_complete':full_usage,'model_activity_recorded':bool(model_activity),'configurations':configs,'summaries':summaries,'trials':results,'limitations':['Artifacts and usage are host-reported; hashes prove integrity, not provenance or truth. Human review references are reported, not independently authenticated.','This offline scorer runs no models, CRM commands or providers. A completed report is not live-host acceptance or completion of the four-week pilot.','Repeated scenarios are not independent customer samples. Intervals are descriptive, not evidence of production superiority or causal uplift. No winner is selected.']}


def main():
    p=argparse.ArgumentParser(description=__doc__)
    p.add_argument('--scenarios',required=True,type=Path)
    p.add_argument('--trials',required=True,type=Path)
    p.add_argument('--output',required=True,type=Path)
    a=p.parse_args()
    try:
        report=evaluate(a.scenarios,a.trials)
        # Exclusive private output: never overwrite an earlier report or follow a symlink.
        fd=os.open(a.output,os.O_WRONLY|os.O_CREAT|os.O_EXCL,0o600)
        with os.fdopen(fd,'w') as f: json.dump(report,f,indent=2);f.write('\n')
        print(json.dumps({'status':report['status'],'matrix_complete':report['matrix_complete'],'all_state_checks_passed':report['all_state_checks_passed']}))
        return 0 if report['status']=='recorded_checks_passed' else 2
    except (ValueError,TypeError,KeyError,OSError,OverflowError) as error:
        # Do not print private input paths or source payloads.
        print(json.dumps({'error':'invalid_evaluation_input_or_output','detail':str(error) if isinstance(error,ValueError) else type(error).__name__}),file=sys.stderr)
        return 1

if __name__=='__main__':sys.exit(main())
