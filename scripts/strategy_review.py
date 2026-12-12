#!/usr/bin/env python3
"""Offline holdout review. No provider calls, deployments or strategy changes."""
import argparse
from collections import defaultdict
from datetime import datetime, timedelta, timezone
import json
import math
import os
from pathlib import Path
import statistics
import sys

from evaluate_agents import artifact, integer, name, read_json, require, wilson
from pilot_report import day, instant, report


def frozen_forecast(plan, data, gaps):
    """Score predictions committed before exposure against a frozen base rate."""
    model = plan['forecast']
    total, wins = model['baseline_customers'], model['baseline_conversions']
    require(name(model['model_version']) and integer(total, 10**9) and total >= 30
            and integer(wins, total) and name(model['baseline_snapshot_ref'])
            and instant(model['baseline_as_of']) <= instant(plan['registered_at']),
            'invalid frozen baseline')
    predictions = {}
    for row in plan['assignments']:
        bp = row['probability_bps']
        require(integer(bp, 10000), 'probability must be integer basis points')
        predictions[row['customer_ref']] = bp
    # Margin variance is unrelated to the validity of a forecast score.
    blockers = [g for g in gaps if g not in ('degenerate_interval', 'insufficient_segment_support')]
    result = dict(model_version=model['model_version'], baseline_rate=wins/total,
                  planned=len(predictions), gaps=blockers, scores=None,
                  cost_minor=None, automatic_activation=False)
    if blockers:
        return result
    bins = defaultdict(list)
    model_losses, base_losses, costs = [], [], defaultdict(list)
    converted = 0
    for row in data['rows']:
        if row['customer_ref'] not in predictions:
            continue
        bp = predictions[row['customer_ref']]
        y = int(row['converted'])
        converted += y
        bins[min(bp//2000,4)].append((bp/10000, y))
        model_losses.append((bp/10000-y)**2)
        base_losses.append((wins/total-y)**2)
        cost = row.get('execution_cost_minor')
        if cost is not None:
            require(integer(cost), 'invalid execution cost')
            costs[row['arm']].append(cost)
    n = len(model_losses)
    require(n == len(predictions) and n >= 30, 'incomplete paired population')
    result['cost_observations'] = sum(map(len,costs.values()))
    if result['cost_observations'] == n:
        result['cost_minor'] = sum(map(sum,costs.values()))
        result['cost_by_arm'] = {arm:dict(n=len(values), total_minor=sum(values),
                                          mean_minor=statistics.mean(values))
                                 for arm,values in costs.items()}
    else:
        blockers.append('missing_execution_cost')
    calibration = []
    for index, pairs in sorted(bins.items()):
        count = len(pairs)
        bucket = dict(lower_bps=index*2000, upper_bps=(index+1)*2000,
                      n=count, estimates=None)
        if count >= 30:
            successes = sum(y for _, y in pairs)
            bucket['estimates'] = dict(predicted=statistics.mean(p for p,_ in pairs),
                                       observed=successes/count, wilson95=wilson(successes,count))
        calibration.append(bucket)
    delta = statistics.mean(a-b for a,b in zip(model_losses,base_losses))
    # Each paired loss difference lies in [-1,1]. Fixed sample, independent customers.
    radius = math.sqrt(2*math.log(40)/n)
    result['scores'] = dict(n=n, converted=converted, conversion=converted/n,
        conversion_wilson95=wilson(converted,n), calibration=calibration,
        model_brier=statistics.mean(model_losses), baseline_brier=statistics.mean(base_losses),
        paired_delta=delta, paired_hoeffding95=[max(-1,delta-radius),min(1,delta+radius)])
    return result


def rollback_review(data, result, plan_path):
    """Evaluate a single frozen holdout. Never select or deploy a strategy."""
    plan, digest = read_json(plan_path)
    require(isinstance(plan, dict) and type(plan['schema_version']) is int and plan['schema_version'] == 1,
            'invalid experiment plan')
    require(data['plan_sha256'] == digest and name(plan['experiment_id']) and name(plan['revision']),
            'unbound experiment plan')
    for field in ('cutoff', 'end', 'currency', 'strategy', 'control'):
        require(plan[field] == data[field], 'experiment definition changed')
    cutoff, end = day(plan['cutoff']), day(plan['end'])
    require(instant(plan['registered_at']).date() < cutoff, 'late registration')
    minimum, loss, gain = plan['minimum_per_arm'], plan['loss_limit_minor'], plan['minimum_gain_minor']
    require(integer(minimum, 5000) and minimum >= 30 and integer(loss) and integer(gain),
            'invalid thresholds')
    assignments = plan['assignments']
    require(isinstance(assignments, list) and 0 < len(assignments) <= 10000, 'invalid assignment list')
    expected = {}
    for row in assignments:
        key = row['customer_ref']
        require(name(key) and key not in expected and name(row['segment'])
                and row['arm'] in (plan['strategy'], plan['control'])
                and cutoff <= day(row['assigned']) <= end - timedelta(days=90),
                'invalid or immature planned assignment')
        expected[key] = (row['segment'], row['assigned'], row['arm'])
    actual = {r['customer_ref']: (r['segment'], r['assigned'], r['arm'])
              for r in data['rows'] if day(r['assigned']) >= cutoff}
    gaps = []
    if expected != actual:
        gaps.append('assignment_mismatch')
    if data.get('randomized') is not True or data.get('census_complete') is not True:
        gaps.append('unverified_design')
    if result['unknown']:
        gaps.append('missing_outcomes')
    if result['abstained'] or not result['temporal']:
        gaps.append('insufficient_segment_support')
    counts = {arm: sum(a[2] == arm for a in expected.values()) for arm in (plan['strategy'], plan['control'])}
    if min(counts.values()) < minimum:
        gaps.append('insufficient_arm_size')
    comparison = result['margin_comparison']
    decision = 'withhold'
    if comparison and comparison['approximate_95'][0] == comparison['approximate_95'][1]:
        gaps.append('degenerate_interval')
    if not gaps and comparison:
        lower, upper = comparison['approximate_95']
        if upper < -loss:
            decision = 'review_rollback'
        elif lower > gain:
            decision = 'review_gain'
        else:
            decision = 'inconclusive'
    elif not gaps:
        gaps.append('missing_comparison')
    if 'forecast' in plan:
        result['frozen_forecast'] = frozen_forecast(plan, data, gaps)
    else:
        require(all('probability_bps' not in row for row in assignments), 'forecast definition required')
    if gaps:
        result['margin_comparison'] = None
    return dict(experiment_id=plan['experiment_id'], revision=plan['revision'], plan_sha256=digest,
                strategy=plan['strategy'], control=plan['control'], decision=decision, gaps=gaps,
                planned_counts=counts, minimum_per_arm=minimum, loss_limit_minor=loss,
                minimum_gain_minor=gain, rollback_target=plan['control'] if decision=='review_rollback' else None,
                automatic_rollback=False)


def review(path, plan_path=None):
    data, digest = read_json(path)
    require(isinstance(data, dict) and data.get('kind') in ('fixture','host_reported'), 'invalid provenance')
    require(('plan_sha256' in data) == (plan_path is not None), 'provide both plan and binding')
    cutoff, end = day(data['cutoff']), day(data['end'])
    as_of = instant(data['as_of'])
    require(cutoff < end <= as_of.date() and as_of <= datetime.now(timezone.utc), 'period must be closed')
    require(name(data['strategy']) and name(data['control']) and data['strategy'] != data['control'], 'distinct versions required')
    currency = data['currency']
    require(isinstance(currency,str) and currency.isascii() and currency.isalpha() and currency.isupper() and len(currency)==3,'invalid currency')
    rows = data['rows']
    require(isinstance(rows,list) and 0 < len(rows) <= 10000, 'nonempty cohort required')
    arms = {data['strategy']: [], data['control']: []}
    seen, training, test = set(), defaultdict(list), []
    unknown = immature = 0
    for row in rows:
        key = row['customer_ref']
        require(name(key) and key not in seen and name(row['segment']), 'unique customer and segment required')
        seen.add(key)
        start = day(row['assigned'])
        require(start < end and row['arm'] in arms and row['currency']==currency,'invalid assignment')
        close = start + timedelta(days=90)
        if close > end or start < cutoff < close:
            immature += 1
            continue
        y, margin = row['converted'], row['net_margin_minor']
        if y is None or margin is None:
            unknown += 1
            continue
        require(type(y) is bool and type(margin) is int and abs(margin)<=10**12,'invalid outcome')
        if close <= cutoff:
            training[row['segment']].append(y)
        else:
            test.append((row['segment'], y))
            arms[row['arm']].append(margin)
    train = [y for cohort in training.values() for y in cohort]
    scored = [(statistics.mean(training[k]),y) for k,y in test if len(training[k])>=30]
    result = dict(input_sha256=digest, kind=data['kind'], currency=currency, unknown=unknown,
                  immature_or_straddling=immature, train=len(train), holdout=len(test),
                  scored=len(scored), abstained=len(test)-len(scored), temporal=None,
                  margin_comparison=None, automatic_activation=False)
    if len(scored)>=30 and not unknown and data.get('census_complete') is True:
        base = statistics.mean(train)
        result['temporal'] = dict(segment_brier=statistics.mean((p-y)**2 for p,y in scored),
            baseline_brier=statistics.mean((base-y)**2 for _,y in scored),
            conversion_wilson95=wilson(sum(y for _,y in scored),len(scored)))
    a,b = arms.values()
    if min(len(a),len(b))>=30 and not unknown and data.get('randomized') is True and data.get('census_complete') is True:
        delta = statistics.mean(a)-statistics.mean(b)
        radius = 1.96*math.sqrt(statistics.variance(a)/len(a)+statistics.variance(b)/len(b))
        result['margin_comparison'] = dict(strategy=data['strategy'],control=data['control'],strategy_n=len(a),
            control_n=len(b),difference_minor=delta,approximate_95=[delta-radius,delta+radius])
    if plan_path is not None:
        result['strategy_review'] = rollback_review(data, result, plan_path)
    return result


def reconcile_weeks(path, final, summary):
    """Compare original weekly captures with the closing census without exposing IDs."""
    gaps, evidence = set(), []
    manifest, digest = read_json(path)
    require(digest == summary['input_sha256'], 'closing manifest changed')
    pins = manifest.get('weekly_manifests', [])
    if not pins:
        return ['weekly_manifests_required'], evidence
    require(isinstance(pins, list) and len(pins)==4 and len(summary['weeks'])==4,
            'expected four weekly manifests')
    covered = set()
    for pin, window in zip(pins, summary['weeks']):
        original = artifact(path.parent, pin)
        require(all(original[field] == manifest[field] for field in ('pilot_id','owner_ref','kind')),
                'weekly pilot identity changed')
        require(original['start']==window['start'] and original['end']==window['end']
                and (day(window['end'])-day(window['start'])).days==7,
                'weekly boundary mismatch')
        weekly = {}
        part = report(path.parent / pin['path'], weekly)
        require(part['input_sha256']==pin['sha256'], 'weekly manifest changed')
        observed = instant(original['as_of'])
        require(day(window['end']) <= observed.date() and observed <= instant(manifest['as_of']),
                'weekly observation outside closing horizon')
        if not original['census_complete']:
            gaps.add('weekly_incomplete_census')
        if not part['summary']['due_commitments']:
            gaps.add('empty_weekly_cohort')
        evidence.append(dict(start=window['start'], input_sha256=pin['sha256'],
                             due_commitments=part['summary']['due_commitments'], original_gaps=part['gaps']))
        for key, prior in weekly.items():
            current = final.get(key)
            if current is None:
                gaps.add('weekly_record_omitted')
                continue
            if prior['eligible']:
                covered.add(key)
            if any(prior[k]!=current[k] for k in ('journey','currency','due','created','confirmed','actionable')):
                gaps.add('weekly_cohort_changed')
            if (current['updated'] < prior['updated'] or
                    (prior['state']!='open' and prior['state']!=current['state']) or
                    (prior['fulfilled'] and prior['fulfilled']!=current['fulfilled'])):
                gaps.add('weekly_outcome_changed')
            if prior['policy_compliant'] is False and current['policy_compliant'] is not False:
                gaps.add('weekly_policy_violation_removed')
            for field in ('cost_micros','interventions','incidents','duration_ms'):
                if prior[field] is not None and (current[field] is None or current[field]<prior[field]):
                    gaps.add('weekly_metric_reduced')
    if covered != {k for k,v in final.items() if v['eligible']}:
        gaps.add('weekly_population_mismatch')
    return sorted(gaps), evidence


def pilot(path):
    final = {}
    r = report(path, final)
    weekly_gaps, evidence = reconcile_weeks(path, final, r)
    gaps = list(r['gaps']) + weekly_gaps
    if r['kind']!='host_reported':
        gaps.append('synthetic')
    if (day(r['end'])-day(r['start'])).days!=28 or any(not w['period_closed'] or not w['due_commitments'] for w in r['weeks']):
        gaps.append('four_populated_closed_weeks_required')
    gaps.extend('missing_'+k for k,v in r['journeys'].items() if not v['due_commitments'])
    return dict(input_sha256=r['input_sha256'], weekly_evidence=evidence, gaps=gaps, ready_for_human_review=not gaps, automatic_activation=False)


def main():
    parser=argparse.ArgumentParser()
    parser.add_argument('mode',choices=['pilot','experiment'])
    parser.add_argument('input',type=Path)
    parser.add_argument('output',type=Path)
    parser.add_argument('--plan',type=Path,help='Frozen experiment plan required when input contains plan_sha256')
    args=parser.parse_args()
    try:
        require(args.mode=='experiment' or args.plan is None,'plan is only for experiment mode')
        r=pilot(args.input) if args.mode=='pilot' else review(args.input,args.plan)
        with os.fdopen(os.open(args.output,os.O_CREAT|os.O_EXCL|os.O_WRONLY,0o600),'w') as f:
            json.dump(r,f,indent=2,allow_nan=False)
        return 0 if r.get('ready_for_human_review') or (r.get('kind')=='host_reported' and r.get('temporal') and r.get('margin_comparison')
            and not r.get('frozen_forecast',{}).get('gaps')) else 2
    except (KeyError,TypeError,ValueError,OSError,AttributeError,OverflowError) as exc:
        print('Invalid review input or output:',type(exc).__name__,file=sys.stderr)
        return 1


if __name__=='__main__':
    sys.exit(main())
