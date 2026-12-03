# Reliable commands and scoped agents

Alpha 0.3 adds `crm_execute_command` across MCP, CLI and HTTP. Example arguments:

```json
{
  "key": "lead-import-42",
  "operation": "save_opportunity",
  "opportunity": {"title": "Pilot", "stage": "lead", "currency": "USD"}
}
```

For `create_draft`, supply `draft` with `deal_id`, `recipient`, and `body` instead.
Exactly one operation payload is accepted. Opportunity updates require the observed
`id` and `version`. Responses contain `value` and `replayed`.

Reuse the same key and arguments after a timeout or lost response. The mutation,
success event and result commit in one SQLite transaction. Replays return the
original result even after subsequent updates or restart. A different payload
with the same actor/key fails with `idempotency_conflict`. Keys are scoped to the
principal identity and retained indefinitely. A new intent needs a new key.
Failures roll back without reserving the key. SQLite busy errors may be retried
with the identical key/payload. Do not change keys to recover an unknown outcome.
Keyed updates still enforce optimistic concurrency on first execution.

This is local SQLite idempotency only. Native Markdown entity creation, legacy
unkeyed writes, sending and external systems are not covered. `create_idempotency`
remains false for the legacy general-create capability; `idempotent_commands`
lists supported operations explicitly. Alpha 0.4 also supports native task and
scheduler transitions; see [Tasks and scheduler](TASKS-AND-SCHEDULER.md). No command sends anything.

## Owner-controlled policy

Without a policy file, the process trusts the local OS owner and attributes SQLite
writes to `local-owner`. With `--policy FILE`, or automatically when the workspace
contains `policy.json`, callers must authenticate. Invalid configuration fails
startup; there is no fallback to trusted-owner mode. Policy changes take effect
when the process restarts.

A policy contains principals with unique IDs, unique SHA-256 token digests and
explicit scopes. Generate a high-entropy token outside the repository, store its
SHA-256 hexadecimal digest in the policy, and supply the token privately. Never
use a human password or the synthetic test credentials in production.

```json
{
  "principals": [{
    "id": "research-agent",
    "token_sha256": "REPLACE_WITH_64_HEX_CHARACTERS",
    "scopes": {
      "brain:read": "allow",
      "opportunities:read": "allow",
      "opportunities:write": "allow",
      "drafts:write": "require_approval"
    }
  }]
}
```

Supported scopes: `brain:read`, `brain:write`, `opportunities:read`,
`opportunities:write`, `drafts:read`, `drafts:write`, `audit:read`,
`tasks:read`, `tasks:write`, `jobs:read`, `jobs:write`, `jobs:work`,
`intelligence:read`, `intelligence:write`, `analytics:read`, `automation:write`,
`signals:read`, `health:read`. See the intelligence contract for combinations.
Values: `allow`, `deny`, `require_approval`. Missing scopes deny. Approval-required
operations return `approval_required` without writing; no approval grant tool
exists yet. Capabilities are available to every authenticated principal and
report their ID and configured scopes, never token digests.

CLI/MCP read `CRM_AGENT_TOKEN` from the process environment. HTTP requires
`Authorization: Bearer TOKEN` for each tool request. Identity comes from the token
mapping, never from tool arguments. Scoped agents use `crm_execute_command` for
opportunity/draft writes; the older mutation tools return `command_required`.
MCP discovery still lists all tools; calls enforce scopes before source access.

In policy mode, HTTP disables all console/static and legacy API routes. CLI
`doctor`, `search`, `export` and `init` are unavailable in policy mode; use scoped
tools. The service still binds to loopback. This is not a public remote service,
per-record tenancy, or OS sandbox: an actor with host file/process access can read
the database or change the policy. Run untrusted agents separately with access to
the tool transport only, and keep the policy, workspace and service environment
under the trusted operator's control. Scopes apply to the whole configured brain
and CRM workspace, not individual folders, entities or records.

## Audit and storage

`crm_list_events` takes `after` (last event ID, default 0) and `limit` (1–100,
default 20). Events contain actor, operation, command key, request hash, record ID
and timestamp. Replays do not create duplicate events. Legacy SQLite writes are
attributed to `local-owner`. Old v1 events retain their original table; they are
not retroactively assigned identities or exposed by this new command event feed.

Only successful SQLite mutations are covered. Reads, denied/failed requests and
native file writes are not audited. The audit is not tamper-proof against the OS
owner. Events exclude source text, draft bodies and tokens; the command ledger
contains original mutation results and therefore must be protected like CRM data.
Keys should be opaque identifiers, not secrets or personal data.

Opening an older database transactionally upgrades it through v4, preserving
existing records and adding command, event, task, job, source watermark, insight, budget, signal and worker-status tables. Future schema versions are rejected. JSON export remains a
record export and omits the ledger/audit; preserve the complete SQLite database
and brain files for a backup, stopping all writers first.

Dispatch replay exception: `begin_dispatch` returns the original attempt token
with current action state and `send_authorized: false`. It is a reconciliation
receipt, never another permission to send. See FOLLOW-THROUGH.md.
