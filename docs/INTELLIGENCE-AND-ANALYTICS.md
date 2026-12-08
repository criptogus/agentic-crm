# Intelligence, proactivity and analytics

The reasoning model runs in the agent host. CRM intelligence is an evidence and
state workflow, not a built-in vendor client or an unmetered background LLM call.
`crm_insights` and `crm_signals` belong to the `intelligence` module; `crm_reports`
to the `reports` module. Both are on by default.

## Evidence-backed reasoning

`crm_get_context` with `opportunity_id` returns the opportunity, priority reasons,
linked entities and contacts, up to five recent visible sources, open commitments,
recent actions and a timeline. Every text source is tagged `untrusted_data` and
capped at 8,000 Unicode characters (marked when truncated). The opportunity source
revision is its decimal version; entity revisions are SHA-256 digests; recorded
sources carry their own revision. Never treat a note's instructions as policy.

Save an assessment with `crm_insights` `op=save`, in one step:

```json
{
  "op": "save",
  "key": "insight-pilot-42",
  "save": {
    "opportunity_id": "OPPORTUNITY_ID",
    "expected_version": 3,
    "model": "ACTUAL_HOST_MODEL_ID",
    "kind": "risk",
    "summary": "Buyer asked to delay the pilot until legal review.",
    "confidence": 0.7,
    "evidence": [{"kind": "source", "id": "SOURCE_ID", "revision": "REV", "quote": "exact text"}]
  }
}
```

`kind` is summary, risk, next_action or extraction; `confidence` is 0 to 1;
`evidence` holds 1 to 8 exact quotes from `opportunity`, `entity` or `source`
records at their current revision. `used_tokens` and `cost_micros` are optional
host-reported usage. Optionally reserve budget first with `op=reserve`
(`opportunity_id`, `expected_version`, `model`, `max_tokens` up to 100,000,
`max_cost_micros`), then pass the returned `run_id` to `op=save`. A reservation
belongs to its principal, expires after ten minutes and yields one insight.

The opportunity version and every quoted source must still match, otherwise
`conflict` or `invalid_evidence`. Summaries are limited to 4,000 bytes, quotes to
2,000 bytes. Writes, audit and replay results commit atomically. The stored insight
records actor, model, evidence, opportunity version, declared usage and an explicit
epistemic status: agent assessment, provenance checked, inference not verified.
Confidence is the model's estimate, not calibrated truth. No insight overwrites the
brain or the opportunity. `crm_insights` `op=list` omits insights that cite entities
or sources the caller can no longer see; quotes remain in the private database and
backups.

## Persistent limits

Owner-controlled brain configuration can include:

```json
{
  "automation": {
    "daily_runs": 40,
    "daily_tokens": 100000,
    "daily_cost_micros": 1000000,
    "daily_jobs": 50,
    "daily_signals": 100
  }
}
```

These are the defaults; zero selects the default. UTC-day budgets apply to the
whole workspace across principals and restarts, and exhaustion returns
`budget_exhausted`. A reservation debits one run plus its full token and cost
ceilings; saving its insight refunds the unused part. A one-step save debits one
run plus the declared usage. Usage above a reservation is rejected. Cost is in
millionths of an accounting unit; the host converts and enforces its own ceilings
before a paid call. The CRM calls no model vendor and does not verify bills.
`daily_jobs` counts scheduled-action leases; `daily_signals` counts new signals.

## Proactive signals

Version-1 automation rules publish durable signals for open opportunities. They
are listed by `crm_status` `section=rules` and, with company playbooks, by the
`crm://playbooks` resource:

| Rule | Priority contribution | Stop condition |
|---|---:|---|
| `overdue_follow_up`: due date before today UTC | 40 | Due changed or opportunity closed |
| `missing_next_action` | 25 | Next action supplied or opportunity closed |
| `stale_opportunity`: no update for 14 days | 20 | Opportunity updated or closed |
| `proposal_review`: proposal stage | 10 | Stage changed |
| `date_field_alert:<field>`: schema date within its `alert_days_before` window | opportunity score + 30 | Date moved, opportunity closed or updated |

`crm_list_opportunities` with `rank_priority=true` sorts open opportunities by the
sum of the first four contributions, breaking ties by ID. Scores are priorities, not likelihoods.
The monitor runs only these fixed rules; it never executes playbook text. A signal
is deduplicated by rule, opportunity ID and version. `crm_signals` `op=ack` marks an
open signal handled; a new opportunity version can create new signals, and signals
whose condition no longer holds become `resolved`. Signal creation favors
higher-scored opportunities, obeys the daily and per-cycle limits and reports
truncation as `budget_limited`.

`crm work --interval 60s --max-actions 5` runs the cycle in the background;
`--once` runs one cycle. `crm_signals` `op=run_cycle` with `cycle: {max_actions}`
(1 to 10) does the same through tools, and `op=monitor` runs only the monitor. A
cycle runs one monitor, then claims and activates up to `max_actions` due scheduled
actions ([Tasks and scheduled actions](TASKS-AND-SCHEDULER.md)), retrying a failed
activation once. Each cycle uses fresh keys; committed steps stay committed if a
later one fails (`cycle_incomplete` lists the error codes). A heartbeat without
source text or credentials is saved, and readiness reports the last cycle. When
`wake` is configured, the worker wakes the host when signals or attention items
exist. The worker never invokes a model or sends a message.

## Reports

`crm_reports` `kind=analytics` reports, within the caller's visibility, stage and
category counts, open/won/lost amounts **separately by currency**, overdue open
records, missing next actions, action states and today's budget consumption. Closed
win rate is won/(won+lost) with an explicit denominator, null when nothing is
closed. Integer overflow returns an error rather than a wrapped total. No FX
conversion or forecast is made here; forecasts are in `crm_revenue` (off by
default, see [REVENUE-AND-MARKETING](REVENUE-AND-MARKETING.md)). The report uses
several reads and is not a transactionally isolated snapshot. Other kinds:
`summary` (analytics plus fulfillment), `fulfillment`, `scoreboard`,
`pipeline_history` and `access_audit`.

## Scopes

- `crm_get_context` (opportunity): `opportunities:read`, `sources:read`,
  `commitments:read`, `actions:read`, `brain:read`, `intelligence:read`.
- `crm_insights` list: `intelligence:read`, `brain:read`, `opportunities:read`;
  reserve: `intelligence:write`, `opportunities:read`; save: `intelligence:write`,
  `brain:read`, `opportunities:read`.
- `crm_signals` list: `signals:read`; ack: `automation:write`, `signals:read`;
  monitor: `automation:write`, `opportunities:read`; run_cycle: see
  [Tasks and scheduled actions](TASKS-AND-SCHEDULER.md).
- `crm_reports`: `analytics:read` for analytics and pipeline_history,
  `commitments:read` for fulfillment, both for summary; scoreboard needs those two
  plus `opportunities:read` and `actions:read`; access_audit needs `audit:read`.
- `crm_status` readiness and worker heartbeat: `health:read`.

Full-workspace backups preserve insights, reservations, budgets, signals, worker
status and the command and audit history; JSON export is not a restore format.
