# Canonical tasks and durable draft jobs

Alpha 0.4 adds a pull scheduler operated by agents through MCP, CLI or HTTP.
It prepares local drafts; it does not send messages, invoke models, complete tasks,
or invoke a model. Alpha 0.5 supplies `crm work` and `crm_run_cycle` to drive local
monitoring and draft jobs; an agent runtime can also poll the primitive tools.

## Task authority

Native brain workspaces default to native SQLite tasks. Use `save_task` through
`crm_execute_command` with `task: {title, owner, state}`. State is `open`, `done`
or `canceled`; optional `due` is RFC3339. Updates require the current `id` and
`revision`. A stale update cannot reopen a completed task. An explicit update with
the current revision can reopen it. `owner` is task metadata, not authentication.

`crm_list_tasks` returns canonical IDs and revisions. A job stores only a task
reference `{provider, id, revision}`; it never owns an external task's state.
Preparing a draft leaves the canonical task unchanged.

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
that configuration file. `mode: native` explicitly selects native tasks;
`mode: disabled` disables tasks even for a native brain. A JSON namespace must be
nonempty and cannot be `native-tasks`. The source file format is:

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
Files over 1 MiB, malformed/duplicate tasks, missing sources, stale timestamps and
timestamps more than 30 seconds in the future fail closed.

A successful scheduler mutation records a provider timestamp/hash watermark.
Subsequent reads reject older snapshots or different contents with the same
timestamp. The watermark holds no task body and is not a second canonical store.
Canceled jobs never revive when a source is restored. The source remains
responsible for correct revisions and current contents; a new timestamp alone
cannot prove freshness of each task. Snapshot reads are not atomic with changes
in the external system. This bridge is not a direct `ops_store`/`vault_tasks`
connector, and live deployment against those systems has not been validated.
No external task file is modified by this application.

## Agent workflow

All mutations use `crm_execute_command` and exactly one matching payload. Reuse a
key only when retrying the identical intent. `crm_capabilities` lists operations.

1. Read a canonical task with `crm_list_tasks` and an opportunity.
2. Schedule a job:

```json
{
  "key": "follow-up-42",
  "operation": "schedule_job",
  "schedule": {
    "task": {"provider": "native-tasks", "id": "TASK_ID", "revision": "1"},
    "due": "2026-12-04T12:00:00Z",
    "max_attempts": 3,
    "draft": {"deal_id": "OPPORTUNITY_ID", "recipient": "robot@example.test", "body": "Prepared follow-up"}
  }
}
```

3. Poll `claim_job` with `claim: {lease_seconds: 30}` and a **new key for each new
   poll**. An uncertain poll response must be retried with its original key.
4. A nonempty response contains a job, lease owner, token and expiration. No due
   work returns `job: null`. Replaying a claim returns its historical result;
   it does not renew the lease. Never infer current ownership from a replay.
5. Use `finish_job` with `finish: {id, token}` while the lease is valid. The task
   revision/state is checked again. Draft insertion, job success, audit and command
   result commit atomically. The returned `draft_id` is a local creation receipt,
   not a delivery receipt. Exactly one draft can be created by a successful job.
6. For a failed attempt, use `retry_job` with `retry: {id, token, reason}`. For an
   explicit administrative stop, use `cancel_job` with `cancel: {id}`.

Lease duration is 1–300 seconds. Attempt budget is 1–10 and counts each acquired
lease, including crashed workers. Retry delays are 1, 2, 4, ... seconds, bounded by
the attempt budget. Expired leases become claimable on the next poll; exhausted
jobs become terminal `failed`. There is no automatic lease renewal. The clock is
the host UTC clock; this is one SQLite scheduler authority, not distributed clocks.

Jobs move `pending → leased → succeeded`, with retry back to `pending` or terminal
`failed`/`canceled`. Claims process at most 100 due/expired candidates. Poll again
with a new key if a batch only cleaned up terminal candidates. Changed, removed or
completed canonical tasks cancel the job instead of preparing a draft. Unavailable
or stale sources block execution without falling back to another task authority.
A revision change cancels even if the task remains open; rescheduling is an explicit
new intent. No canceled/failed job is automatically reopened.

`crm_list_jobs` is paginated and omits lease tokens. It includes draft payloads;
grant `jobs:read` only to agents allowed to inspect those payloads. Payloads and
lease tokens are stored in the private database/command ledger. Keep command keys
and retry reasons free of secrets. Successful transitions are attributable audit
events; denied calls and reads remain outside the current audit coverage.

## Required scopes

| Operation | Required scopes |
|---|---|
| `crm_list_tasks` | `tasks:read` |
| `save_task` | `tasks:write` and native provider |
| `crm_list_jobs` | `jobs:read` |
| `schedule_job` | `jobs:write`, `tasks:read`, `drafts:write` |
| `claim_job` | `jobs:work`, `tasks:read` |
| `finish_job` | `jobs:work`, `tasks:read`, `drafts:write`, current lease ownership |
| `retry_job` | `jobs:work`, current lease ownership |
| `cancel_job` | `jobs:write`, `jobs:read` (its result contains the job) |

Scopes apply to the configured workspace, not individual jobs. `jobs:work` exposes
the payload of claimed jobs. Scheduling does not grant future execution authority;
the finishing principal must have the required scopes when it calls. Policy is
loaded at process startup, so restart services after policy revocation. HTTP
requests are authenticated independently; tool arguments cannot choose an actor.

## E2E verification

`python3 scripts/verify.py` builds the real binary and runs both
`scripts/smoke_agent.py` (CLI plus actual stdio MCP) and
`scripts/e2e_scheduler.py` (real HTTP service plus CLI, native and external modes).
The latter kills/restarts services with live leases, races authenticated workers,
rejects stale tokens, checks replay and one-draft outcomes, enforces due times and
retry budgets, revokes scopes, completes canonical tasks, and rejects stale or
regressed external snapshots. Every workspace, credential and task is synthetic.

SQLite schema v3 preserves existing CRM data and adds tasks, jobs and snapshot
watermarks transactionally. Record export includes native tasks and jobs without
lease tokens, but is not a restorable backup. Stop writers and back up the complete
workspace/database to preserve the ledger, audit and scheduler recovery state.
