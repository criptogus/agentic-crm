# Canonical tasks and scheduled actions

Tasks live in `crm_tasks`. Scheduled outbound work is a `crm_actions` action with
`scheduled_for` and an optional canonical `task` reference. The `crm work` worker
activates due actions; activation only moves an action into the normal approval
and dispatch lifecycle ([FOLLOW-THROUGH](FOLLOW-THROUGH.md)). The scheduler never
sends a message, invokes a model or completes a task.

## Task authority

Native brain workspaces default to native SQLite tasks. Create or update one with
`crm_tasks` `op=save`, a `key` and `task: {title, owner, state}`. State is `open`,
`done` or `canceled`; optional `due` is RFC3339. A new task omits `id` and
`revision`; its revision starts at `1`. Updates require the current `id` and
`revision`, otherwise `conflict`, so a stale update cannot reopen a completed task.
An explicit update with the current revision can reopen it. `owner` is task
metadata, not authentication.

A task with `kind: "follow_up"` is a follow-up obligation with stricter
closure: `done` requires `completed_at` + `evidence_ref`, `archived` requires
`archived_at` + a per-item `archive_reason` (there is no bulk archive), and
follow-ups never close as `canceled`. See
[FOLLOWUP-TRIAGE-PANEL](FOLLOWUP-TRIAGE-PANEL.md).

`crm_tasks` `op=list` returns canonical IDs and revisions. An action stores only a
task reference `{provider, id, revision}`; it never owns an external task's state.
Activating an action leaves the canonical task unchanged.

Connected Markdown workspaces default to **tasks disabled**. They do not create a
second native task store when a source is missing. The operator can explicitly
select native tasks if the existing brain has no task system, or configure the
read-only JSON bridge in the brain configuration:

```json
{
  "tasks": {
    "mode": "json",
    "path": "canonical-tasks.json",
    "namespace": "my-task-system",
    "max_age_seconds": 60
  }
}
```

This is an excerpt to merge into a valid brain configuration. Paths resolve from
that configuration file. `mode: native` explicitly selects native tasks (provider
`native-tasks`); `mode: disabled` disables tasks even for a native brain. A JSON
namespace must be nonempty and cannot be `native-tasks`. The source file format is:

```json
{
  "generated_at": "2026-12-03T12:00:00Z",
  "tasks": [{
    "id": "canonical-42",
    "revision": "source-revision-7",
    "title": "Review pilot",
    "owner": "sales-agent",
    "state": "open"
  }]
}
```

The timestamp above is illustrative. The authorized source must publish a fresh
snapshot atomically, with unique stable IDs and revisions that change whenever a
task changes. The default freshness limit is 60 seconds, configurable up to 300.
Files over 1 MiB, malformed or duplicate tasks, missing sources, stale timestamps
and timestamps more than 30 seconds in the future fail closed (`source_unavailable`).

A successful scheduled-action transition records a provider timestamp/hash
watermark. Later reads reject older snapshots, or different contents with the same
timestamp. The watermark holds no task body and is not a second canonical store.
Canceled actions never revive when a source is restored. The source remains
responsible for correct revisions and current contents; snapshot reads are not
atomic with changes in the external system. No external task file is modified.

## Scheduling an action

```json
{
  "op": "plan",
  "key": "follow-up-42",
  "plan": {
    "opportunity_id": "OPPORTUNITY_ID",
    "channel": "email",
    "recipient": "robot@example.test",
    "body": "Prepared follow-up",
    "scheduled_for": "2026-12-04T12:00:00Z",
    "task": {"provider": "native-tasks", "id": "TASK_ID", "revision": "1"},
    "max_attempts": 3
  }
}
```

The action starts in `scheduled`. With only a `task`, it is due immediately. The
task must be open at the given revision when planned. `max_attempts` (1 to 10,
default 3) is valid only with `scheduled_for` or `task`. Contact-hour rules are
checked at dispatch, not at planning.

Each worker cycle claims due actions with a lease, revalidates the task and
activates them. Activation applies the current `execution` policy: the action moves
to `awaiting_approval` (the approval window starts then) or to `ready`. If the
canonical task changed, closed or disappeared, the action becomes `canceled` with
reason `task_changed`; rescheduling is a new plan with a new key. An unavailable or
stale task source blocks activation without falling back to another authority.

Agents normally plan and then react to `awaiting_approval` or `ready` through
`crm_events` or `crm_signals`. The lease operations below are what the worker
uses; another runtime can call them directly:

- `op=claim` with `claim: {lease_seconds}` (1 to 300) and a **new key per poll**.
  It returns an action with lease owner, token and expiry, or `action: null`.
  Replaying a claim key returns its historical result and does not renew the lease.
- `op=activate` with `activate: {id, token}` while the lease is valid; otherwise
  `lease_lost`.
- `op=retry` with `retry: {id, token, reason}` after a failed activation. The action
  returns to `scheduled` with a delay of 1, 2, 4, ... seconds, or becomes `failed`
  when attempts are exhausted. Keep reasons free of secrets (max 200 bytes).
- `op=cancel` with `cancel: {id}` stops a `scheduled`, `leased`,
  `awaiting_approval` or `ready` action.

Every acquired lease counts as an attempt, including crashed workers, and spends
one unit of the `daily_jobs` budget. There is no automatic lease renewal; expired
leases become claimable again. A claim examines at most 100 due candidates. The
clock is the host UTC clock; this is one SQLite authority, not distributed clocks.
`crm_actions` `op=list` omits lease tokens but includes message bodies, so grant
`actions:read` only to principals allowed to read them.

## Required scopes

| Operation | Required scopes |
|---|---|
| `crm_tasks` `op=list` | `tasks:read` |
| `crm_tasks` `op=save` | `tasks:write` and the native provider |
| `crm_actions` `op=list` | `actions:read` |
| `crm_actions` `op=plan` | `actions:plan`, `opportunities:read` |
| `crm_actions` `op=record_historical` | `actions:plan`, `opportunities:read` (record-only; never `actions:dispatch`) |
| `crm_actions` `op=claim`, `op=activate` | `actions:work`, `tasks:read` (activate also needs the current lease) |
| `crm_actions` `op=retry` | `actions:work` and the current lease |
| `crm_actions` `op=cancel` | `actions:plan`, `actions:read` |
| `crm_signals` `op=run_cycle` | `automation:write`, `opportunities:read`, `actions:work`, `tasks:read` |

The `worker` role preset holds the worker's scopes. Scopes apply to the whole
workspace; activation is checked against the activating principal's scopes when it
calls. Policy is loaded at process startup, so restart services after revocation.

## E2E verification

`python3 scripts/verify.py` builds the real binary and runs, among others,
`scripts/smoke_agent.py` (CLI plus stdio MCP) and `scripts/e2e_scheduler.py` (real
HTTP service plus CLI, native and external JSON task modes). The latter restarts
services with live leases, races authenticated workers for one claim, checks
replays, rejects stale tokens, retries and exhausts attempts, cancels on canonical
task completion and confirms that external task files are never written. Every
workspace, credential and task is synthetic.

## SQLite source adapter

The optional [task bridge](INTEGRATION-VERIFICATION.md#read-only-canonical-sqlite-task-bridge)
publishes this JSON contract from an explicitly selected canonical SQLite table.
It never changes task authority, writes the source, or installs host scheduling.

Historical reconciliation uses `crm_actions op=reconcile_historical` with
`actions:plan`, `actions:read` and `opportunities:read`; it is record-only and checks
current opportunity visibility before replay. See [historical evidence](FOLLOW-THROUGH.md#import-historical-evidence-without-sending).
