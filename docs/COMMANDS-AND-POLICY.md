# Idempotent writes and scoped agents

## Idempotency keys

Every mutating operation takes an idempotency `key` (1 to 200 bytes) on the tool
itself, next to its payload. Example `crm_save_opportunity` arguments:

```json
{
  "key": "lead-import-42",
  "opportunity": {"title": "Pilot", "stage": "lead", "currency": "USD"}
}
```

Other tools take an `op` plus one payload (`crm_actions` `op=plan` with `plan`).
Opportunity updates require the observed `id` and `version`. Responses contain
`value` and `replayed`. `crm_status` lists keyed operations under
`idempotent_mutations`; [REFERENCE](REFERENCE.md) maps each to its scopes.

Reuse the same key and arguments after a timeout or lost response. The mutation,
its event and the stored result commit in one SQLite transaction. A replay returns
the original result with `replayed: true`, even after later updates or a restart.
The same key with a different payload fails with `idempotency_conflict`. Keys are
scoped to the principal and retained indefinitely, so a new intent needs a new key.
Failures roll back without reserving the key. SQLite busy errors may be retried
with the identical key and payload. Do not change keys to recover an unknown
outcome. Keyed updates still enforce optimistic concurrency on first execution.

Authenticated agents must supply a key (`command_required` otherwise). The local
owner without a policy may omit it; the CRM then generates a random key, so that
call is not safe to retry. Native Markdown entity writes go through the same ledger;
a newly created file is removed if its transaction fails. Sending through a
connector and external systems are outside the ledger.

Dispatch replay exception: replaying a `crm_actions` `op=dispatch` key returns the
original attempt with current action state and `send_authorized: false`. It is a
reconciliation receipt, never another permission to send. See
[FOLLOW-THROUGH](FOLLOW-THROUGH.md).

## Owner-controlled policy

Without a policy file, the process trusts the local OS owner and attributes writes
to `local-owner`. With `--policy FILE`, or automatically when the workspace contains
`policy.json`, callers must authenticate. Invalid configuration fails startup;
there is no fallback to trusted-owner mode. Policy changes take effect when the
processes restart.

A policy lists principals with unique IDs and unique SHA-256 token digests. A
principal usually takes a `role` preset (`lead_gen`, `sdr`, `sales`, `crm_manager`,
`approver`, `worker`; see `crm_status` `section=roles`); explicit `scopes` are
merged over the preset and win. For `person`, `team`, `visibility` and `brain`
projections see [PEOPLE-AND-TEAMS](PEOPLE-AND-TEAMS.md) and
[PRIVACY-AND-ISOLATION](PRIVACY-AND-ISOLATION.md). `crm setup` generates tokens and
the policy; never use a human password or the synthetic test credentials.

```json
{"principals": [{"id": "sales-agent", "role": "sales",
  "token_sha256": "REPLACE_WITH_64_HEX_CHARACTERS",
  "scopes": {"actions:dispatch": "deny"}}]}
```

Supported scopes: `brain:read`, `brain:write`, `brain:read_confidential`,
`opportunities:read`, `opportunities:write`, `opportunities:manage`, `audit:read`,
`events:read`, `tasks:read`, `tasks:write`, `intelligence:read`,
`intelligence:write`, `analytics:read`, `automation:write`, `signals:read`,
`health:read`, `sources:read`, `sources:write`, `commitments:read`,
`commitments:write`, `actions:read`, `actions:plan`, `actions:work`,
`actions:dispatch`, `approvals:grant`, `backups:read`, `backups:write`,
`backups:run`, `contacts:read`, `contacts:write`, `learning:read`,
`learning:write`, `marketing:read`, `marketing:write`, `revenue:read`,
`revenue:write`. Values: `allow`, `deny`, `require_approval`. Missing scopes deny.
A `require_approval` scope returns `approval_required` without writing; it is not
the outbound approval flow, which goes through `crm_actions`. Outbound approvals
also need the `approver` role unless `execution.allow_chat_approval` is true; see
[APPROVAL-MODES](APPROVAL-MODES.md). `crm_status` `section=capabilities` needs no
scope; other sections need `health:read`. Token digests are never returned.

CLI and MCP read the token from `--token-file` (a mode-0600 file, preferred) or
`CRM_AGENT_TOKEN`. HTTP requires `Authorization: Bearer TOKEN` on each
`POST /api/tools/NAME`. Identity comes from the token, never from tool arguments.
Calls enforce scopes before source access.

HTTP has one data path, `POST /api/tools/NAME`, with or without a policy; the old
`/api/deals`, `/api/brain`, `/api/entities`, `/api/actions`, `/api/schema` and
`/api/export` routes were removed (use `crm export` for a JSON export). In policy
mode, HTTP serves only the owner console's static files (which carry no data) and
the scoped tool endpoint. The CLI allows
only `serve`, `mcp`, `call`, `work` and `doctor`. The service binds to 127.0.0.1 and
rejects non-loopback hosts and cross-origin requests. This is not a public remote
service, per-record tenancy or an OS sandbox: an actor with host file or process
access can read the database, tokens or policy. Run untrusted agents in isolated
mode (`crm mcp --remote URL --token-file FILE`) so they hold only their own token
and never open the workspace. Scopes apply to the whole workspace, narrowed only by
visibility and brain projections.

## Audit and storage

`crm_events` takes `after` (last event ID, default 0), `limit` (1 to 100, default
50), optional `operations`, `record_ids`, `skip_actor`/`skip_self`, and
`timeout_seconds` (0 to 30) to wait for a matching event. It returns events and a
`cursor` for the next call. With `events:read` you see events for records visible to
you; `audit_all=true` with `audit:read` returns the workspace-wide ledger. Events
contain actor, operation, command key, request hash, record ID and timestamp.
Replays do not create duplicate events. System transitions (for example
`signal.created`, `action.activated`) are events too.

Reads that disclose records, and refusals (`forbidden`, `not_found`,
`approval_required`), go to a separate read audit: actor, tool, record ID and
decision, never content or queries. Read it with `crm_reports` `kind=access_audit`
(`audit:read`). Retention is `access.read_audit_days` (default 180). Writes to it
are best effort; failures are counted in `crm_status`. Neither log is tamper-proof
against the OS owner. Events exclude source text, message bodies and tokens; the
command ledger holds original results and must be protected like CRM data. Keys
should be opaque identifiers, not secrets or personal data.

Opening an older database upgrades it transactionally and preserves existing
records; newer schema versions are rejected. JSON export is a record export, not a
restore format and omits the ledger and audit. Use encrypted backups
([BACKUPS](BACKUPS.md)) or stop all writers and copy the whole workspace.
