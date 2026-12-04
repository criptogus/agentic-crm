# Agent communication and response budgets

Every call must resolve a current task, uncertainty or state transition. Use the
same JSON contract over CLI, MCP and HTTP: `ok` plus `data`, or `error` with a
stable code, retryability and recovery. Do not narrate requests back to the CRM.

## Minimal operating loop

1. Read `crm_status` once per session. The default `section=session` includes
   identity, enabled tool names, approval policy and communication rules.
   Fetch `section=schema`, `capabilities`, `readiness` or another section only
   when needed. `section=all` retains the previous complete discovery response.
2. Find a specific work item using filters and `limit=5`. Prefer IDs from the
   wake digest. Avoid whole-workspace searches and repeated status reads.
3. Read one `crm_get_context` for that item. Ask for only the fields needed to
   decide the next action. Read verbatim sources only for necessary evidence.
4. Write one intent with a stable idempotency key and the observed version.
   Keep the receipt; do not reread unchanged state to confirm a successful write.
5. Tell the orchestrator only the outcome, blocker and next action. If no work
   remains, stop. Use worker wakes, or `crm_events` with `after` and
   `timeout_seconds` (up to 30), preserving its returned cursor. Do not busy-poll.

## Enforced output budget

Successful read responses default to **16,384 bytes of compact JSON**. The budget
covers the result envelope, before MCP wrapping. Errors retain their full recovery
message. Mixed tools apply this budget only to an explicit allowlist of read
operations. Writes always return complete receipts, including approval hashes,
versions and dispatch information; `output` controls on writes are rejected before
execution. Existing `crm_learning` response-ingestion payloads remain unchanged.

All tools advertise optional read controls:

```json
{"query":"Acme","limit":5,"output":{"fields":["items.id","items.name"],"max_bytes":2048}}
```

`output.fields` selects paths inside `data` (up to 20, dot separated). Paths work
through arrays, for example `items.id`. Omit it for all fields. Pagination cursors,
counts, issues and source trust/truncation flags remain available. Selection runs
**after authorization, visibility filtering and read audit**. A selector cannot
restore hidden data or suppress a refusal.

`output.max_bytes` accepts 512–262144 bytes; omit it for the 16 KiB default.
If the complete selected result exceeds the budget, the CRM returns
`response_too_large` without data, with `retryable=false`. It never cuts JSON,
transcripts or approval payloads to fit. Narrow filters, page size or fields first.
Only request a larger budget for evidence the current task actually requires;
never retry the identical oversized request. Size limits bound disclosure to an
agent; they do not limit database query cost or replace source retention limits.

Machine CLI output and MCP resources use compact JSON. MCP resources also enforce
a 16 KiB budget; use the corresponding tool with focused fields or an explicit
budget for larger data. MCP tool results retain
structured content and the SDK's text fallback for client compatibility; clients
should consume one representation rather than inject both into model context.

## Measurement and limits

The synthetic fixture tests measure serialized UTF-8 bytes for full discovery,
session discovery and selected reads; `scripts/e2e_communication.py` reports actual
before/after sizes. These are **not exact model token counts or billing savings**.
Different models, tokenizers, schemas and runtimes have different costs. This CRM
has no model inside and cannot enforce the host agent's reasoning budget or stop
an external runtime from making repeated calls. It enforces response budgets and
publishes the operating protocol; the runtime must honor stop/wake behavior.

Compatibility: callers that relied on the previous default full status must send
`{"section":"all"}`. Large reads must narrow their request or supply an explicit
budget. Existing mutation results and authorization rules are preserved.
