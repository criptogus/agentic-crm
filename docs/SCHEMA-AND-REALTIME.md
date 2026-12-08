# Schema, post-sale, real-time and history

Alpha 0.7 adds four capabilities without adding connectors. All configuration is
owner-controlled in `config.json`; agents discover it and cannot change it.
Full example: [examples/schema/config.schema-example.json](../examples/schema/config.schema-example.json).

## 1. Pipelines, stages and custom fields

`schema.pipelines`: up to 20 pipelines, each with 2–20 stages. Every stage has a
`category` — `open`, `won` or `lost` — so analytics, win rate, playbooks and
follow-through work with any stage names. `kind` is `sales` (default) or `account`.
The built-in `default` pipeline (lead, qualified, proposal, won, lost) stays
available unless you redefine it, so existing data keeps working.

`schema.fields`: up to 100 typed fields — `text`, `number`, `date` (YYYY-MM-DD),
`enum` (with `options`), `boolean`, `money` (`{"amount_minor", "currency"}`).
Optional `required`, `pipelines` (where it applies) and, for dates,
`alert_days_before`. Omission disables alerts; explicit zero alerts on the due date
and afterward.

Opportunities carry `pipeline`, `stage` and `fields`. The CRM validates every write:
unknown pipeline, a stage from another pipeline, unknown or mistyped fields and
missing required fields are rejected. `category` is always derived from the stage;
a value sent by an agent is ignored. IDs are lowercase letters, digits and `_`.

Agents read the `crm://schema` resource (or `crm_status` with `section: "schema"`) before saving. Invalid schemas stop the CRM at start-up.

## 2. Post-sale with the same engine

Model customers as an `account` pipeline (onboarding → active → renewal → renewed /
churned) with fields such as `renewal_date` and `health_score`. Commitments, actions,
approvals and receipts keep working after the sale.

Any date field with `alert_days_before` publishes a signal
`date_field_alert:<field>` once the date is within that many days (or already past)
on an open opportunity. One rule covers renewals, trial ends, proposal validity or
contract milestones. The signal clears when the date moves, the opportunity closes
or changes, or it is acknowledged. Signals respect the daily signal budget.

## 3. Real-time coordination

`crm_events` with `after`, optional `operations`, `record_ids`, `skip_self` and `timeout_seconds` (up to 30)
blocks until a matching event exists, then returns `{events, cursor}`. Store the
cursor and pass it as `after` next time; it advances past filtered-out events.
Use it so the sales agent wakes when the SDR hands off, or the approver relay wakes
when an action is planned. Events carry actor, operation and record ID only.
Requires `events:read`, included in every role preset.

Loopback webhooks: `webhooks: [{url, operations?}]`, `http` on 127.0.0.1, localhost
or ::1 only, at most 10. The background worker posts
`{"contract":"agentic-crm/v1","event":{...}}` for new matching events in order, at
least once; a failure stops that URL for the round and resumes from the same
event on the next cycle. Use them to wake a local GrokBot process; expose nothing
publicly. Redirects are rejected, proxies are disabled and the transport dials
only numeric loopback addresses (localhost maps to 127.0.0.1).

## 4. Timeline and pipeline history

`crm_get_context` with `opportunity_id` or `entity_id` merges, newest first, stage
changes, sources, promises and their resolution, planned actions, approvals and
delivery outcomes with receipts — for one opportunity or every opportunity of an
account. This combined view requires opportunities, sources, commitments and
actions read scopes.

Each stage change is recorded with its pipeline and time. `crm_reports` (`kind: "pipeline_history"`, optional `days`) returns per pipeline and stage how many opportunities entered and exited,
average days spent (completed stays only) and how many later reached a won stage.
History starts when schema v6 is installed; earlier changes were not recorded.
Entries and exits count distinct opportunities per stage within the window.
Completed stays exiting within the window contribute their full dwell time, even
when entered earlier. Reached-won counts distinct opportunities with an entry in
the window and a subsequent won transition; prior wins do not count.
This is throughput, not a forecast.

Webhook batches serialize across workers using the SQLite write transaction. Each
URL has a five-second delivery budget per cycle. Receivers must acknowledge quickly
and queue CRM work asynchronously; a synchronous callback that waits for a CRM
write can time out while delivery holds the write lock. Duplicate URL entries are
rejected; combine operation filters in a single subscription. Consumers must dedupe
by event ID because a crash after receipt but before cursor commit can redeliver.
