# Agent operations: intake, decisions, execution and evidence

This is the shared operational contract for GrokBot and other agent hosts. Skills
and enabled modules alone do not activate it. A deployment needs actual identities,
authorized source bindings, a scheduler/trigger, a routed agent and recorded results.
No new model, channel connector, authority or recurring timer is created by this guide.

## Two independent loops

- **CRM worker**: `crm work` monitors existing CRM state, activates due scheduled
  outbound actions, maintains a heartbeat/backups and optionally emits wake digests.
  It calls no model and performs no external data import or channel send.
- **Host operations**: a supported GrokBot/runtime trigger runs bounded intake,
  qualification, follow-up, pipeline review or owner reporting. It supplies connectors
  and reasoning. `scheduled_for` is not a generic cron for these workflows.

Run the worker once under host process supervision; confirm it restarts after a
host reboot. Do not start a second worker from every cron. Register host jobs only
through an interface the installed runtime actually supports. A configured wake
URL is not proof that a receiver exists or routes work to the right agent.

## The required cycle

1. Reconcile unknown prior delivery before planning any replacement send.
2. Check due, authorized intake/change detection. An empty internal CRM cannot
   establish that external sources have no work. Missing sources mean blocked.
3. Reconcile new data, retaining IDs, revisions, replay keys and committed cursors.
4. Prioritize CRM attention and open signals within the assigned role and budget.
5. Read focused context; choose a source-backed intervention or a durable handoff.
6. Execute within policy; retain versions, approval hashes and provider outcomes.
7. Record results and the next trigger. Acknowledge only addressed signals.
8. Stop at the work/time/model budget or when legitimate idle is established.

For intake use [crm-ingest](../skills/crm-ingest/SKILL.md); for decisions/execution
use [the role-aware GrokBot contract](../skills/grokbot/SKILL.md). Receiving data
and completing a commercial task are different outcomes.

## Role assignments

| Role | Work and durable outcome | Boundary |
| --- | --- | --- |
| lead_gen | Incremental discovery, native entity reconciliation, lead/source registration; handoff to named SDR | No insights save, outbound planning or dispatch under the preset |
| sdr | Qualification with evidence, initial outreach and follow-up; stage/owner/next action | No invented qualification or dates; actual scopes still govern |
| sales | Meetings, commitments, proposals, scheduled follow-up and outcomes | Send only after dispatch clearance; unknown delivery is reconciled |
| crm_manager | Assignment, pipeline interventions, owner report and operational review | Cannot dispatch; route sending to an SDR/sales identity |
| worker | Deterministic monitor, activation, backups and wakes | No inference or channel sending |
| approver | Human approval of exact messages | Never install its key as an agent credential |

Assign actual directory IDs; role names are not agent IDs. Missing permission is
blocked work, not a reason to copy another token or widen policy. The manager's
handoff changes ownership with the current version; the receiving agent reads it
with its own credential and resumes the workflow.

## Cadence template (not installed crons)

`examples/operations/operations.template.json` contains disabled examples:

| Routine | Suggested trigger | Assigned role | Completion |
| --- | --- | --- | --- |
| Intake | Source webhook, or incremental check every 30 minutes | lead_gen | Source receipts/checkpoints or verified no changes |
| Qualification | After intake, on a new/changed lead | sdr | Evidence-backed stage/next action/handoff |
| Follow-up | After intake, on due work or approval event | sales | Outcome receipt, next schedule or explicit blocker |
| Pipeline review | Weekdays at 08:00 in the selected timezone | crm_manager | Bounded interventions, owners and next triggers |
| Owner report | Friday at 17:00 in the selected timezone | crm_manager | Owner-language report and host delivery reference |

These are examples, not business authorization. Replace IDs, timezone, source
binding and budgets; explicitly enable selected jobs. Avoid model calls for
unchanged sources or empty queues. The host enforces the declared model/time
budgets before paid work; the local coordinator cannot meter provider spending.

## Optional deterministic coordinator (POSIX, Python 3.10+)

Keep the edited manifest and state private, outside the external brain and public
repository. The template is not automatically enabled by setup or by a skill.

```sh
python3 scripts/agent_ops.py validate --manifest /private/crm-operations.json
python3 scripts/agent_ops.py poll --manifest /private/crm-operations.json \
  --state /private/crm-operations-state.json --max-jobs 3 --lease-seconds 300
```

`poll` atomically leases due jobs and prints JSON for the host to route to their
actual agent IDs. It calls no model, connector or runtime cron API. **Do not install
an OS cron that discards this output**: that claims work without executing it.
A GrokBot job handler must consume the jobs, dispatch each to its role, and finish
them after durable results. With no configured jobs it returns `not_configured`,
not a false healthy idle. Pending intake dependencies block downstream jobs.
Active leases prevent concurrent dispatch; failed/expired runs retry with stable
CRM mutation keys. A blocked job backs off for 15 minutes and advances no cursor.

After a successfully reconciled source batch, write a private evidence file:

```json
{
  "sources": [{"id":"inbound","cursor":"provider-cursor-42","changed":true,
    "crm_receipts":["command:stable-record-revision-key"]}],
  "result_refs": ["handoff:existing-opportunity-id"]
}
```

```sh
python3 scripts/agent_ops.py finish --manifest /private/crm-operations.json \
  --state /private/crm-operations-state.json --run-id RUN_ID \
  --outcome worked --evidence /private/intake-result.json
```

For no changes, use `idle` with an explicit unchanged source result and its cursor.
For unavailable sources use `blocked` with `{"reason_code":"connector_unavailable"}`;
never advance cursors. The helper rejects changed sources without CRM receipt
references, missing source results, duplicate finish and expired leases. Receipt
references are **host-reported**, not independently verified: the host must check
actual tool receipts. The state file is a private host artifact, not a new CRM
authority or substitute for canonical external tasks.

Interval schedules use UTC time slots; daily/weekly schedules use the manifest's
IANA timezone (Monday=0). Daily jobs are due only on the current selected day after
their local time; missed past days are not backfilled automatically. Use a lease
longer than the assigned bounded run; there is no lease renewal in this version.
Do not edit identities, source bindings or dependencies mid-run: stop dispatch,
settle active leases, review checkpoints, then activate the revised manifest.

## Deployment and evidence gate

1. Check installed binary/role scopes and load the correct version of each skill.
2. Register MCP and verify actual runtime identity and tool discovery.
3. Bind approved sources and a bounded initial history window. Never default to
   importing an entire mailbox, vault or lead database.
4. Register the real host trigger, routes and failure/backoff behavior. Record its
   actual job IDs, timezone and next execution; verify a trigger reaches the agent.
5. In an isolated fixture, run empty-CRM/new-input, replay, denied role, stale lease,
   source outage and unknown-delivery scenarios. Confirm dependency/cursor behavior.
6. Run one operator-authorized pilot journey. Record last source check, last cursor,
   items imported, meaningful decisions, scheduled/completed actions, handoffs,
   failures and next triggers. Blank/not configured is never reported as operational.

Operational success means a useful decision/action and its evidence, or a verified
idle/blocker. Tool discovery, heartbeat and a count of saved contacts are insufficient.
The helper does not install live GrokBot jobs; host acceptance remains necessary.
