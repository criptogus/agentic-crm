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

from evaluate_agents import name, read_json, require, wilson
from pilot_report import day, instant, report


def review(path):
    data, digest = read_json(path)
    require(isinstance(data, dict) and data.get('kind') in ('fixture','host_reported'), 'invalid provenance')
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
    return result


def pilot(path):
    r = report(path)
    gaps = list(r['gaps'])
    if r['kind']!='host_reported':
        gaps.append('synthetic')
    if (day(r['end'])-day(r['start'])).days!=28 or any(not w['period_closed'] or not w['due_commitments'] for w in r['weeks']):
        gaps.append('four_populated_closed_weeks_required')
    gaps.extend('missing_'+k for k,v in r['journeys'].items() if not v['due_commitments'])
    return dict(input_sha256=r['input_sha256'], gaps=gaps, ready_for_human_review=not gaps, automatic_activation=False)


def main():
    parser=argparse.ArgumentParser()
    parser.add_argument('mode',choices=['pilot','experiment'])
    parser.add_argument('input',type=Path)
    parser.add_argument('output',type=Path)
    args=parser.parse_args()
    try:
        r=pilot(args.input) if args.mode=='pilot' else review(args.input)
        with os.fdopen(os.open(args.output,os.O_CREAT|os.O_EXCL|os.O_WRONLY,0o600),'w') as f:
            json.dump(r,f,indent=2,allow_nan=False)
        return 0 if r.get('ready_for_human_review') or (r.get('kind')=='host_reported' and r.get('temporal') and r.get('margin_comparison')) else 2
    except (KeyError,TypeError,ValueError,OSError,AttributeError,OverflowError) as exc:
        print('Invalid review input or output:',type(exc).__name__,file=sys.stderr)
        return 1


if __name__=='__main__':
    sys.exit(main())
