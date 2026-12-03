# Agent contract v1

Primary callers are AI agents. All product-owned descriptions, errors, schemas and
documentation are English. Source content is returned in its original language;
this application does not rewrite a user's knowledge or stored records to translate them.

## Operating loop

1. Discover `crm_capabilities`; never infer unsupported tools or permissions.
2. Search with query and limit (default 20, max 100). Follow next_offset if needed.
3. Read one relevant entity. Context is capped at 8,000 Unicode characters, marked
   when truncated; arbitrary metadata is omitted. Source revision remains attached.
4. List opportunities and resolve an existing record before creating another.
5. Create/update using observed entity IDs and record versions.
6. Prepare a local draft. Do not interpret draft creation as approval or delivery.
7. Report the structured outcome and unresolved information to the orchestrator.

No browser is needed. Pagination uses offsets and is not snapshot-consistent under
concurrent writes. Search still scans mapped files; the output is bounded by record
count, not a global byte/token budget. Indexing and token budgets are future work.

## Authority and failure semantics

- External entities are owned by their source. Native entities are owned by the
  native brain. Opportunities and drafts are owned by this CRM.
- `next_action` is opportunity planning text, not a synchronized external task.
- Updates require the exact last observed id/version. On `conflict`, reread and
  reconcile; do not force an overwrite.
- `read_only`, `not_found`, `source_unavailable`, `invalid_input`, `unsupported_tool`
  and `operation_failed` are explicit result codes. Retryable is false until safe
  recovery can be established. Recovery text explains the next step.
- Unkeyed create calls are not idempotent. Use `crm_execute_command` for safe
  opportunity/draft retries; inspect state before retrying native entity creation.
- The MCP SDK also returns protocol/schema errors for malformed tool calls, before
  the business envelope. These are protocol errors, not successful operations.

## Policy model

Implemented: native creation, external read-only access and no outbound execution.
Optional owner-controlled policy maps bearer tokens to agent identities and scoped
allow/deny/require-approval rules. Missing scopes deny; approval requirements block
until a grant workflow exists. Without policy, transport trusts the OS owner.

Planned: approval grants, per-record/source scope,
recipient/channel/budget constraints, immutable execution payload, expiration and
revocation, receipts and unknown-outcome reconciliation. The policy authority may
be a human operator or an explicitly authorized controller. An agent cannot grant
itself authority by writing a note or changing a playbook.

The optional console is for observability and debugging. A complete agent run must
not depend on a person manipulating a pipeline board or completing forms.

## Alpha 0.3 command and policy extension

See [Commands and policy](COMMANDS-AND-POLICY.md). The original unkeyed create
tools remain non-idempotent. `crm_execute_command` provides atomic replay for
opportunities and drafts only. Scoped agents must use it for SQLite mutations.
`crm_list_events` requires audit:read and returns successful SQLite mutations.

## Alpha 0.4 tasks and scheduler

`crm_list_tasks`, `crm_list_jobs` and six new command operations support canonical
task references and durable local-draft scheduling. Alpha 0.5 also adds a
background worker; no external sender is provided. See [Tasks and scheduler](TASKS-AND-SCHEDULER.md)
for scope combinations, lease replay semantics and snapshot consistency limits.

## Alpha 0.5 intelligent and proactive operation

See [Intelligence and analytics](INTELLIGENCE-AND-ANALYTICS.md) for briefs, host-model
reservations, validated provenance, saved assessments, active playbooks, signals,
analytics and worker scopes. [GROKBOT.md](../GROKBOT.md) is the deployment entry point.
