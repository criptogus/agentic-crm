# Follow-up tasks, identity triage and the single panel

Three operational loops that keep relationship work from going stale: a
follow-up is a task with an evidence-bearing closure, an unmatched contact
waits in a triage queue with an owner and an SLA instead of being merged into
a look-alike, and one panel read aggregates digest, pipeline, tiers,
follow-up closure and triage without duplicating any data.

## Follow-up as a task with state

A canonical task with `kind: "follow_up"` is a follow-up obligation (call,
send, check back). It uses the same task authority as every other task
([TASKS-AND-SCHEDULER](TASKS-AND-SCHEDULER.md)) — native tasks, or the
read-only external JSON snapshot, which may carry the same fields — with
stricter closure rules than a general task:

| State | Requires | Notes |
|---|---|---|
| `open` | `title`, `owner`, optional `due`, `entity_id`, `opportunity_id` | No closure fields; reopening a closed follow-up clears them |
| `done` | `completed_at` (RFC3339, not in the future) **and** `evidence_ref` | `evidence_ref` points at where the proof lives: a source ID, a delivery receipt, a message ID |
| `archived` | `archived_at` **and** `archive_reason` | The reason is for this single item; there is no bulk archive operation, by design |

Follow-ups never close as `canceled`, and general tasks never use `archived`
(they keep `open`/`done`/`canceled`). Closing is one `crm_tasks op=save` per
item with the current `revision`, so a stale update cannot silently close or
reopen someone else's follow-up. An existing follow-up cannot be downgraded to
a general task by removing `kind`. Native and external providers reject future
closure timestamps. `evidence_ref` is host-reported, not provider verification.

```json
{"op": "save", "key": "fu-ana-1", "task": {
  "title": "Call Ana Example about the pilot", "state": "open",
  "owner": "sales", "kind": "follow_up", "due": "2026-12-10T15:00:00Z",
  "entity_id": "native:ana-example"}}
```

Completion is measured, not asserted: the panel reports open/overdue/done/
archived counts and `completion_rate = done / (done + archived)` over closed
follow-ups (`null` when none closed yet, so an empty queue never reads as
0% or 100%). This closed-item ratio is not the due-cohort on-time pilot metric;
open/overdue obligations remain separately visible.

## Identity triage queue

When a contact does not confidently match an existing profile — a badge scan,
a forwarded intro, a duplicate candidate that is only a similar name — it
goes to the triage queue instead of being merged or dropped:

```json
{"op": "triage_add", "key": "triage-fair-1", "triage": {
  "ref": "fair-2026:badge-1042", "name": "Alex Example",
  "hint": "Acme, met at a fair",
  "candidate_entity_ids": ["native:alex-1", "native:alex-2"],
  "question": "Is this the Alex from Acme or the Alex from Beta?",
  "owner": "ops"}}
```

- `question` is required: uncertain identity stays in triage with the exact
  question that must be answered recorded on the item.
- Every item has exactly one `owner`: the payload's, else
  `triage.default_owner` from `config.json`, else the caller.
- `due_at` is fixed at creation from `triage.sla_hours` (default 72, max
  8760). `sla_breached` is derived at read time, never stored.
- One open item per `ref`: re-adding the same unmatched contact returns the
  existing item with `deduped: true` instead of forking the queue.
- `op=triage_list` (state `open` by default; `resolved`, `dismissed`, `all`)
  returns visible items oldest-first with `limit`/`offset` pagination and
  `next_offset`, plus a summary over all visible matching items.
- `op=triage_assign` changes owner and/or question with `expected_version`.
- `op=triage_resolve` records the decision: `outcome` is `matched`,
  `created`, `duplicate` (all require `resolved_entity_id`) or `dismissed`,
  and `resolution` — how the recorded question was answered — is always
  required.

Resolving triage **never merges anything**. A `duplicate` outcome records
that two records are the same person; the merge itself stays the explicit,
audited `op=merge` with its own reason ([ACCOUNTS](ACCOUNTS.md)). Never merge
by similar name: `possible` duplicate groups and triage candidates are
questions, not conclusions.

```json
{"triage": {"sla_hours": 48, "default_owner": "ops"}}
```

Triage writes need `contacts:write`; listing needs `contacts:read`. Subject
export/erasure covers triage items like other derived records. Owners follow the
caller's own/team/all policy; candidate/resolved identities must exist in the
caller's brain projection. Reads, dedupe, mutations, events and cached replay all
recheck these boundaries. Task links also recheck ownership and entity projection.

## The single panel

`crm_reports kind=panel` (optional `days`, 1–90, default 7) is the one read
that aggregates the operational picture, computed from the canonical records
at read time without a separate panel cache. Concurrent changes between sources
are possible; the panel is not an atomic cross-source snapshot:

- `digest`: the owner report (waiting approvals, sent outcomes, late
  promises, next actions due) in the workspace language;
- pipeline totals by currency inside the digest, limited to what the caller
  may see;
- `tiers`: visible people/organizations counted by metadata `tier`
  (`profile_tier` also read), with `untiered_entities` counted separately;
- `follow_ups`: the follow-up counts and completion rate above, or
  `status: "unavailable"` with all numeric task statistics omitted when no canonical task provider is configured
  — the panel says so instead of inventing an empty queue;
- `triage` summary plus `triage_queue`: open items oldest-first (max 50;
  `triage_queue_truncated` flags more entries; use paginated `op=triage_list`).

The panel requires `opportunities:read`, `actions:read`,
`commitments:read`, `contacts:read`, `tasks:read` and `brain:read`, and
respects opportunity visibility and brain projections like the reports it
aggregates.

## Verification

`python3 scripts/verify.py` runs the unit tests plus
`scripts/e2e_followup_triage_panel.py`, which drives the real binary through
follow-up closure guards, triage owner/SLA/question/dedupe/resolve, and the
panel aggregate, ownership/projection and replay isolation, subject erasure,
external future timestamps and unknown-versus-zero counts through CLI, HTTP and
actual stdio MCP in a synthetic workspace.

## Upgrade boundary

This increment migrates schema 18 to 19. Back up the database and configuration
before upgrading. Older binaries cannot open schema 19: rollback requires the
matching pre-upgrade database/configuration backup, not just an older executable.
No live workspace migration is performed by the synthetic suite.
