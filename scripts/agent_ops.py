#!/usr/bin/env python3
"""Private host-side routine coordination. Does not call models, connectors or send messages."""
import argparse
import hashlib
from contextlib import contextmanager
from datetime import datetime, timedelta, timezone
import json
import os
from pathlib import Path
import re
import sys
import tempfile
import uuid
from zoneinfo import ZoneInfo

ROLES = {'lead_gen', 'sdr', 'sales', 'crm_manager'}
KINDS = {
    'ingest': ROLES, 'qualify': {'sdr', 'sales', 'crm_manager'},
    'follow_up': {'sdr', 'sales'}, 'pipeline_review': {'crm_manager'},
    'owner_report': {'crm_manager'},
}
NAME = re.compile(r'^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$')


def utc(value=None):
    at = datetime.fromisoformat(value.replace('Z', '+00:00')) if value else datetime.now(timezone.utc)
    if at.tzinfo is None:
        raise ValueError('time must include a timezone')
    return at.astimezone(timezone.utc)


def iso(at):
    return at.isoformat().replace('+00:00', 'Z')


def manifest(path):
    m = json.loads(Path(path).read_text())
    if m.get('version') != 1:
        raise ValueError('unsupported operations manifest version')
    ZoneInfo(m['timezone'])
    agents = m['agents']
    if not agents or any(not NAME.fullmatch(k) or v not in ROLES for k, v in agents.items()):
        raise ValueError('agents must map actual IDs to supported non-owner roles')
    sources = {s['id']: s for s in m['sources']}
    if len(sources) != len(m['sources']) or any(not NAME.fullmatch(k) for k in sources):
        raise ValueError('source IDs must be unique simple names')
    for s in sources.values():
        if not isinstance(s.get('enabled'), bool) or not isinstance(s.get('authorized'), bool):
            raise ValueError('source enabled and authorized must be explicit booleans')
        if s['enabled'] and (not s['authorized'] or not s.get('connector') or not s.get('binding')):
            raise ValueError('enabled sources require authorization, connector and binding')
    routines = {r['id']: r for r in m['routines']}
    if len(routines) != len(m['routines']):
        raise ValueError('routine IDs must be unique')
    for name, r in routines.items():
        if not NAME.fullmatch(name) or r.get('kind') not in KINDS or not isinstance(r.get('enabled'), bool):
            raise ValueError('invalid routine identity, kind or enabled flag')
        if r.get('agent') not in agents or agents[r['agent']] not in KINDS[r['kind']]:
            raise ValueError('routine role cannot perform its assigned workflow')
        if any(s not in sources for s in r.get('sources', [])):
            raise ValueError('routine references an unknown source')
        if r['kind'] == 'ingest' and not r.get('sources'):
            raise ValueError('ingestion requires at least one source')
        if 'objective' in r:
            goal = r['objective']
            if not isinstance(goal,dict) or set(goal)!={'id','subject_ref','metric','target_bps','expires_at'}:
                raise ValueError('objective needs id, subject_ref, metric, target_bps and expires_at')
            if r['kind'] not in ('qualify','follow_up') or any(not NAME.fullmatch(goal[f]) for f in ('id','subject_ref','metric')):
                raise ValueError('use simple objective references on qualify or follow_up only')
            if type(goal['target_bps']) is not int or not 0 <= goal['target_bps'] <= 10000 or not goal['expires_at']:
                raise ValueError('objective requires a bounded target and explicit deadline')
            utc(goal['expires_at'])
        schedule = r['schedule']
        if set(schedule) == {'every_seconds'}:
            if type(schedule['every_seconds']) is not int or not 300 <= schedule['every_seconds'] <= 604800:
                raise ValueError('routine intervals must be 300..604800 seconds')
        elif set(schedule) == {'at', 'weekdays'}:
            if not re.fullmatch(r'(?:[01][0-9]|2[0-3]):[0-5][0-9]', schedule['at']):
                raise ValueError('schedule.at must be HH:MM')
            if not schedule['weekdays'] or any(type(d) is not int or d not in range(7) for d in schedule['weekdays']):
                raise ValueError('weekdays must contain Monday=0 through Sunday=6')
        else:
            raise ValueError('use every_seconds or at plus weekdays')
        monitor = r.get('monitoring')
        if monitor is not None:
            if not isinstance(monitor,dict) or set(monitor)-{'enabled','since','max_delay_seconds','alert_route_ref'} or type(monitor.get('enabled')) is not bool:
                raise ValueError('invalid routine monitoring configuration')
            if monitor['enabled']:
                if not isinstance(monitor.get('since'),str) or not monitor['since'].strip():raise ValueError('monitoring.since requires an explicit timestamp')
                utc(monitor['since'])
                if type(monitor.get('max_delay_seconds')) is not int or not 60 <= monitor['max_delay_seconds'] <= 86400 or not NAME.fullmatch(monitor.get('alert_route_ref','')):
                    raise ValueError('monitoring requires bounded delay and opaque alert route reference')
        b = r['budget']
        if any(type(b.get(k)) is not int or not 1 <= b[k] <= cap for k, cap in [('max_items',100),('max_seconds',1800),('max_model_calls',10)]):
            raise ValueError('routine budgets require bounded items, seconds and model calls')
        if any(d not in routines or d == name for d in r.get('depends_on', [])):
            raise ValueError('invalid routine dependency')
        if r['enabled'] and any(not routines[d]['enabled'] for d in r.get('depends_on', [])):
            raise ValueError('enabled routines cannot depend on disabled routines')
    owners = {}
    for name, r in routines.items():
        if r['enabled'] and r['kind'] == 'ingest':
            for source in r['sources']:
                if source in owners:
                    raise ValueError('each source requires a single enabled ingestion owner')
                owners[source] = name
    visited, active = set(), set()
    def visit(name):
        if name in active:
            raise ValueError('routine dependencies contain a cycle')
        if name in visited:
            return
        active.add(name)
        for dep in routines[name].get('depends_on', []):
            visit(dep)
        active.remove(name); visited.add(name)
    for name in routines:
        visit(name)
    return m, sources, routines


def slot(r, now, tz):
    s = r['schedule']
    if 'every_seconds' in s:
        return str(int(now.timestamp()) // s['every_seconds'])
    local = now.astimezone(tz)
    # No surprise backfill of yesterday's jobs on the first installation.
    if local.weekday() not in s['weekdays'] or local.strftime('%H:%M') < s['at']:
        return None
    return local.date().isoformat() + 'T' + s['at']


@contextmanager
def locked_state(path):
    try:
        import fcntl
    except ImportError:
        raise ValueError('agent_ops requires a POSIX host; use the runtime coordinator on other systems')
    path = Path(path).expanduser().absolute()
    path.parent.mkdir(parents=True, exist_ok=True)
    lock_path = path.with_name(path.name + '.lock')
    if path.is_symlink() or lock_path.is_symlink():
        raise ValueError('state and lock must not be symlinks')
    fd = os.open(lock_path, os.O_CREAT | os.O_RDWR | getattr(os, 'O_NOFOLLOW', 0), 0o600)
    with os.fdopen(fd, 'w') as lock:
        fcntl.flock(lock, fcntl.LOCK_EX)
        state = json.loads(path.read_text()) if path.exists() else {'version':1, 'routines':{}, 'cursors':{}}
        if state.get('version') != 1:
            raise ValueError('unsupported state version')
        yield state
        temp_fd, temp_name = tempfile.mkstemp(prefix='.' + path.name, dir=path.parent)
        try:
            with os.fdopen(temp_fd, 'w') as out:
                json.dump(state, out); out.flush(); os.fsync(out.fileno())
            os.replace(temp_name, path)
        finally:
            if os.path.exists(temp_name):
                os.unlink(temp_name)


def poll(m, sources, routines, state, now, lease_seconds, max_jobs):
    tz = ZoneInfo(m['timezone']); jobs = []; blockers = []
    enabled = {k:r for k,r in routines.items() if r['enabled']}
    if not enabled:
        return {'status':'not_configured','jobs':[], 'blockers':['no_enabled_routines'], 'host_registration':'unverified'}
    due = {k:slot(r, now, tz) for k,r in enabled.items()}
    def complete(k):
        st = state['routines'].get(k,{})
        return due[k] is None or (st.get('last_slot') == due[k] and st.get('last_outcome') in {'worked','idle'})
    order = []; seen = set()
    def visit(k):
        if k in seen: return
        for d in enabled[k].get('depends_on',[]): visit(d)
        seen.add(k);order.append(k)
    for k in enabled: visit(k)
    for k in order:
        r = enabled[k]; st = state['routines'].setdefault(k,{})
        if complete(k): continue
        unavailable = [s for s in r.get('sources',[]) if not sources[s]['enabled'] or not sources[s]['authorized']]
        waiting = [d for d in r.get('depends_on',[]) if not complete(d)]
        if unavailable or waiting:
            blockers.append({'routine':k,'sources_unavailable':unavailable,'waiting_for':waiting}); continue
        if st.get('retry_after') and utc(st['retry_after']) > now:
            blockers.append({'routine':k,'retry_after':st['retry_after']}); continue
        if st.get('lease') and utc(st['lease']['expires_at']) > now:
            blockers.append({'routine':k,'lease_active':True}); continue
        if len(jobs) >= max_jobs: continue
        if lease_seconds <= r['budget']['max_seconds']:
            blockers.append({'routine':k,'reason_code':'lease_shorter_than_run_budget'}); continue
        goal = r.get('objective')
        if goal:
            if now+timedelta(seconds=lease_seconds)>utc(goal['expires_at']):
                blockers.append({'routine':k,'reason_code':'objective_deadline'});continue
            claims = state.setdefault('objective_claims',{})
            subject = goal['subject_ref']
            if goal['id'] in state.get('completed_objectives',{}).get(subject,[]):
                blockers.append({'routine':k,'reason_code':'objective_completed'});continue
            if subject in claims:
                blockers.append({'routine':k,'reason_code':'objective_requires_reconciliation'});continue
        run_id = str(uuid.uuid4())
        st['lease'] = {'run_id':run_id,'slot':due[k],'expires_at':iso(now+timedelta(seconds=lease_seconds))}
        if goal:
            claims[subject]={'run_id':run_id,'objective':goal,'status':'leased'}
            st['lease'].update(objective=goal, issued_at=iso(now), plan_scope=plan_scope(m,sources,r))
        jobs.append({'routine_id':k,'run_id':run_id,'agent':r['agent'],'role':m['agents'][r['agent']],
                     'kind':r['kind'],'budget':r['budget'],'lease_expires_at':st['lease']['expires_at'],
                     'sources':[{**sources[s], 'checkpoint':state['cursors'].get(s)} for s in r.get('sources',[])],
                     'instructions':'Follow docs/AGENT-OPERATIONS.md and the matching skill. Use the assigned agent credential. Finish this run only after durable outcomes; no source changes means no model call is needed.'})
        if goal:
            jobs[-1]['objective']=goal
            binding = json.dumps(['crm-objective-v1',goal['subject_ref'],goal['id']],separators=(',',':'))
            jobs[-1]['action_binding'] = {'objective_key':hashlib.sha256(binding.encode()).hexdigest(),
                                          'objective_expires_at':goal['expires_at']}
            jobs[-1]['instructions'] += ' Copy both action_binding fields into every crm_actions plan for this objective. Never change or omit them.'
            jobs[-1]['contact_authorized']=False
    return {'status':'work' if jobs else ('blocked' if blockers else 'idle'), 'jobs':jobs, 'blockers':blockers,
            'host_registration':'unverified','note':'Jobs are leased, not executed. The host must route them; this command calls no model or connector.'}


def finish(routines, state, now, run_id, outcome, evidence):
    found = [(k,s) for k,s in state['routines'].items() if s.get('lease',{}).get('run_id') == run_id]
    if len(found) != 1:
        raise ValueError('unknown or already completed run')
    name, st = found[0]
    if name not in routines or utc(st['lease']['expires_at']) <= now:
        raise ValueError('stale run lease; do not advance checkpoints')
    if not isinstance(evidence, dict) or set(evidence)-{'sources','result_refs','reason_code'}:
        raise ValueError('evidence accepts sources, result_refs and reason_code only')
    if len(json.dumps(evidence).encode())>16384: raise ValueError('evidence exceeds 16 KiB; retain references, not source bodies')
    def refs(value):
        return isinstance(value,list) and len(value)<=100 and all(isinstance(v,str) and 0<len(v)<=256 for v in value)
    if 'result_refs' in evidence and not refs(evidence['result_refs']): raise ValueError('invalid result references')
    r = routines[name]
    goal=st['lease'].get('objective')
    if goal!=r.get('objective'):
        raise ValueError('objective changed during lease')
    if goal:
        claim=state['objective_claims'][goal['subject_ref']]
        if claim['run_id']!=run_id or claim['objective']!=goal:
            raise ValueError('objective claim mismatch')
        if outcome == 'idle':
            del state['objective_claims'][goal['subject_ref']]
        else:
            claim['status']=outcome
    if outcome == 'blocked':
        if not NAME.fullmatch(evidence.get('reason_code','')): raise ValueError('blocked runs require a simple reason_code')
        if evidence.get('sources'): raise ValueError('blocked runs cannot advance cursors')
        st['retry_after'] = iso(now+timedelta(minutes=15))
    else:
        if 'sources' not in evidence and r.get('sources'): raise ValueError('finish requires a result for every assigned source')
        rows = evidence.get('sources',[])
        if not isinstance(rows,list) or {x.get('id') for x in rows if isinstance(x,dict)} != set(r.get('sources',[])) or len(rows)!=len(r.get('sources',[])):
            raise ValueError('checkpoint sources must match this routine exactly')
        for row in rows:
            if set(row)-{'id','cursor','changed','crm_receipts'}: raise ValueError('source results accept IDs, cursors, changed and CRM receipt references only')
            if 'crm_receipts' in row and not refs(row['crm_receipts']): raise ValueError('invalid CRM receipt references')
            if not isinstance(row.get('cursor'),str) or len(row['cursor'])>4096 or not row['cursor']:
                raise ValueError('source result requires a bounded opaque cursor')
            if type(row.get('changed')) is not bool: raise ValueError('changed must be explicit')
            if row['changed'] and (outcome=='idle' or not row.get('crm_receipts')):
                raise ValueError('changed sources need worked outcome and durable CRM receipt references')
        if outcome == 'worked' and not evidence.get('result_refs'):
            raise ValueError('worked runs require durable result references')
        for row in rows:
            state['cursors'][row['id']] = {'cursor':row['cursor'],'updated_at':iso(now)}
        st['last_slot'] = st['lease']['slot']; st.pop('retry_after',None)
    st['last_outcome'] = outcome; st['finished_at'] = iso(now)
    st['evidence'] = evidence; st['evidence_status'] = 'host_reported_not_independently_verified'
    del st['lease']
    return {'status':outcome,'routine_id':name,'checkpoint_committed':outcome!='blocked'}


def health(m, routines, state, now):
    """Read-only deadline assessment. The host owns routing and delivery receipts."""
    monitored = {k:r for k,r in routines.items() if r['enabled'] and r.get('monitoring',{}).get('enabled')}
    result = {'status':'not_configured', 'monitored_routines':len(monitored), 'checked_deadlines':0,
              'alerts':[], 'awaiting_first_deadline':[], 'delivery_status':'not_attempted',
              'evidence_status':'host_reported_not_independently_verified',
              'note':'Read-only latest-deadline assessment, not a historical missed-run ledger. Host must route alerts with durable deduplication and delivery receipts.'}
    if not monitored: return result
    if not isinstance(state,dict) or state.get('version')!=1 or not isinstance(state.get('routines'),dict):
        raise ValueError('invalid coordinator state')
    tz = ZoneInfo(m['timezone'])
    for name,r in monitored.items():
        config=r['monitoring'];since=utc(config['since'])
        cutoff=now-timedelta(seconds=config['max_delay_seconds'])
        schedule=r['schedule'];expected=None;due=None
        if 'every_seconds' in schedule:
            n=int(cutoff.timestamp())//schedule['every_seconds']
            due=datetime.fromtimestamp(n*schedule['every_seconds'],timezone.utc)
            expected=str(n)
        else:
            local=cutoff.astimezone(tz)
            hour,minute=map(int,schedule['at'].split(':'))
            for back in range(8):
                day=local.date()-timedelta(days=back)
                candidate=datetime(day.year,day.month,day.day,hour,minute,tzinfo=tz)
                if day.weekday() in schedule['weekdays'] and candidate.astimezone(timezone.utc)<=cutoff:
                    due=candidate.astimezone(timezone.utc)
                    expected=day.isoformat()+'T'+schedule['at'];break
        if due is None or due<since:
            result['awaiting_first_deadline'].append(name);continue
        result['checked_deadlines']+=1
        st=state['routines'].get(name,{})
        if not isinstance(st,dict):raise ValueError('invalid routine state')
        last=st.get('last_slot')
        comparable=False
        if last is not None:
            if not isinstance(last,str):raise ValueError('invalid completion slot')
            if 'every_seconds' in schedule:
                if not re.fullmatch(r'[0-9]+',last):raise ValueError('invalid interval completion slot')
                comparable=int(last)>=int(expected) and int(last)<=int(now.timestamp())//schedule['every_seconds']
            else:
                parsed=datetime.strptime(last,'%Y-%m-%dT%H:%M').replace(tzinfo=tz)
                comparable=last>=expected and parsed.astimezone(timezone.utc)<=now
        finished=utc(st['finished_at']) if st.get('finished_at') else None
        refs=st.get('evidence',{}).get('result_refs',[]) if isinstance(st.get('evidence',{}),dict) else []
        completed=comparable and finished is not None and due<=finished<=now and st.get('last_outcome') in {'worked','idle'}
        if r['kind']=='owner_report':
            completed=completed and st.get('last_outcome')=='worked' and isinstance(refs,list) and bool(refs) and all(isinstance(x,str) and x.strip() for x in refs)
        if completed:continue
        key=hashlib.sha256((name+'\0'+expected).encode()).hexdigest()
        result['alerts'].append({'alert_id':key,'routine_id':name,'agent':r['agent'],'kind':r['kind'],
                                 'expected_slot':expected,'deadline':iso(due+timedelta(seconds=config['max_delay_seconds'])),
                                 'reason_code':'completion_unverified_or_overdue','alert_route_ref':config['alert_route_ref']})
    result['status']='attention' if result['alerts'] else 'ok' if result['checked_deadlines'] else 'awaiting_first_deadline'
    return result


def reconcile_subject(state, now, run_id, evidence):
    if not isinstance(evidence,dict) or set(evidence)!={'resolution','review_ref'} or not NAME.fullmatch(evidence['review_ref']):
        raise ValueError('a reviewed resolution and opaque review_ref are required')
    matches=[(key,c) for key,c in state.get('objective_claims',{}).items() if c['run_id']==run_id]
    if len(matches)!=1:
        raise ValueError('unknown or already reconciled objective')
    key,claim=matches[0]
    for routine in state['routines'].values():
        lease=routine.get('lease',{})
        if lease.get('run_id')==run_id and utc(lease['expires_at'])>now:
            raise ValueError('cannot release active work')
    if evidence['resolution'] not in ('verified_no_effect','verified_complete'):
        raise ValueError('unresolved effects must remain blocked')
    if claim['status']=='worked' and evidence['resolution']!='verified_complete':
        raise ValueError('completed work requires completion review')
    state.setdefault('objective_reviews',{})[run_id]=dict(claim,review=evidence,reviewed_at=iso(now))
    if evidence['resolution']=='verified_complete':
        state.setdefault('completed_objectives',{}).setdefault(key,[]).append(claim['objective']['id'])
    del state['objective_claims'][key]
    return {'status':'reconciled','run_id':run_id}


def plan_step(m, sources, routines, state, now, run_id, evidence):
    """Reserve a single internal step against a live objective lease."""
    matches = [(k, st['lease']) for k, st in state['routines'].items()
               if st.get('lease', {}).get('run_id') == run_id]
    if len(matches) != 1:
        raise ValueError('unknown or completed run')
    name, lease = matches[0]
    goal = lease.get('objective')
    if not goal or 'plan_scope' not in lease:
        raise ValueError('planning requires a current objective lease')
    claim = state['objective_claims'].get(goal['subject_ref'], {})
    if claim.get('run_id') != run_id or claim.get('status') != 'leased':
        raise ValueError('objective claim is no longer active')
    fields = {'subject_ref','revision','observed_at','authorized','stalled','commitment_conflict','target_met'}
    if (not isinstance(evidence, dict) or set(evidence)-{'review_ref','review_id'} != fields
            or evidence['subject_ref'] != goal['subject_ref']
            or not NAME.fullmatch(evidence['revision']) or not evidence['observed_at']
            or any(type(evidence[k]) is not bool for k in ('authorized','stalled','commitment_conflict','target_met'))):
        raise ValueError('invalid objective observation')
    observed = utc(evidence['observed_at'])
    r = routines.get(name)
    result = dict(run_id=run_id, contact_authorized=False, steps=[])
    def stop(reason):
        lease['stop_reason'] = reason
        return dict(result, status='stopped', reason_code=reason)
    if lease.get('stop_reason'):
        return stop(lease['stop_reason'])
    if not r or lease['plan_scope'] != plan_scope(m, sources, r) or not evidence['authorized']:
        return stop('authority_or_configuration_changed')
    deadline = min(utc(lease['expires_at']), utc(goal['expires_at']),
                   utc(lease['issued_at']) + timedelta(seconds=r['budget']['max_seconds']))
    if now >= deadline:
        return stop('deadline')
    if (observed < utc(lease['issued_at']) or observed > now or now-observed >= timedelta(seconds=60)
            or (lease.get('last_observed') and observed <= utc(lease['last_observed']))):
        return dict(result, status='refresh_required', reason_code='stale_observation')
    lease['last_observed'] = iso(observed)
    if evidence['target_met']:
        return stop('target_met')
    if evidence['commitment_conflict']:
        return stop('resolve_commitments')
    if not evidence['stalled']:
        return stop('no_stall')
    previous = lease.get('planned_revision')
    if previous == evidence['revision'] and lease.get('draft_reserved'):
        return stop('draft_already_reserved')
    changed = (previous != evidence['revision'] or now >= utc(lease['review_until']))
    budget = r['budget']
    if not changed and (not NAME.fullmatch(evidence.get('review_ref',''))
                        or evidence.get('review_id') != lease['review_id']):
        raise ValueError('a current review reference is required for drafting')
    if changed and lease.get('items', 0) >= budget['max_items']:
        return stop('item_budget_exhausted')
    if not changed and lease.get('calls', 0) >= budget['max_model_calls']:
        return stop('model_budget_exhausted')
    if changed:
        lease['items'] = lease.get('items', 0) + 1
        lease['planned_revision'] = evidence['revision']
        lease['draft_reserved'] = False
        lease['review_id'] = str(uuid.uuid4())
        lease['review_until'] = iso(min(deadline, observed+timedelta(seconds=60)))
    else:
        lease['calls'] = lease.get('calls', 0) + 1
        lease['draft_reserved'] = True
    step = dict(review_id=lease['review_id'], kind='review_stall' if changed else 'prepare_internal_draft',
                priority=1 if changed else 2, revision=evidence['revision'],
                depends_on=[] if changed else [evidence['review_ref']],
                max_model_calls=0 if changed else 1,
                expires_at=lease['review_until'])
    return dict(result, status='replanned' if changed and previous else 'planned',
                steps=[step], invalidate_prior=bool(changed and previous))


def plan_scope(m, sources, routine):
    data = [m, routine, sources]
    return hashlib.sha256(json.dumps(data, sort_keys=True).encode()).hexdigest()


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument('command',choices=['validate','poll','finish','health','reconcile','plan'])
    p.add_argument('--manifest',required=True);p.add_argument('--state');p.add_argument('--now')
    p.add_argument('--lease-seconds',type=int,default=300);p.add_argument('--max-jobs',type=int,default=3)
    p.add_argument('--run-id');p.add_argument('--outcome',choices=['worked','idle','blocked']);p.add_argument('--evidence')
    a = p.parse_args()
    try:
        m,sources,routines = manifest(a.manifest)
        if a.command=='validate':
            print(json.dumps({'status':'valid','enabled_routines':sum(r['enabled'] for r in routines.values()),'host_registration':'unverified'}));return 0
        if not a.state: raise ValueError('--state is required')
        now=utc(a.now)
        if a.command=='health':
            from evaluate_agents import read_json
            path=Path(a.state)
            # Missing state is never silently initialized by a health read.
            if path.is_symlink():raise ValueError('state must not be a symlink')
            state=read_json(path)[0] if path.exists() else {'version':1,'routines':{}}
            result=health(m,routines,state,now)
            print(json.dumps(result));return 0 if result['status']=='ok' else 2
        with locked_state(a.state) as state:
            if a.command=='plan':
                if not a.run_id or not a.evidence:raise ValueError('plan requires run ID and evidence')
                from evaluate_agents import read_json
                result=plan_step(m,sources,routines,state,now,a.run_id,read_json(Path(a.evidence))[0])
            elif a.command=='reconcile':
                if not a.run_id or not a.evidence:raise ValueError('reconcile requires run ID and evidence')
                result=reconcile_subject(state,now,a.run_id,json.loads(Path(a.evidence).read_text()))
            elif a.command=='poll':
                if not 30<=a.lease_seconds<=3600 or not 1<=a.max_jobs<=10:raise ValueError('invalid lease or job limit')
                result=poll(m,sources,routines,state,now,a.lease_seconds,a.max_jobs)
            else:
                if not a.run_id or not a.outcome or not a.evidence:raise ValueError('finish requires run ID, outcome and evidence file')
                result=finish(routines,state,now,a.run_id,a.outcome,json.loads(Path(a.evidence).read_text()))
        print(json.dumps(result));return 2 if a.command=='plan' and not result['steps'] else 0
    except (ValueError,KeyError,TypeError,AttributeError,OSError) as exc:
        print(json.dumps({'status':'error','message':str(exc)}));return 1


if __name__=='__main__':
    sys.exit(main())
