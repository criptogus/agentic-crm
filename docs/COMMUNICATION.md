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
through arrays, for example `items.id`. Omit it for all fields, except on
`crm_list_opportunities`, which defaults to a compact summary (`items.id`,
`items.title`, `items.stage`, `items.amount_minor`, `items.currency`,
`items.entity_id`, `items.contact_ids`, `items.updated_at`) so a full page stays
inside the 16 KiB budget. Pass `output.fields=["items"]` for the complete
records, and raise `output.max_bytes` only if that page still exceeds the budget.
Do not send a compact list item back to `crm_save_opportunity`; that write
replaces the stored record. Pagination cursors,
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

## Examples across transports

Start with `crm_status` and `{}` once. For a focused search:

```sh
printf '%s\n' '{"query":"Acme","limit":5,"output":{"fields":["items.id","items.name"],"max_bytes":2048}}' \
  | crm call --workspace "$CRM_WORKSPACE" --token-file "$CRM_AGENT_TOKEN_FILE" --tool crm_search
```

The same arguments go in the MCP tool call's `arguments`, or the JSON body of
`POST /api/tools/crm_search` with the caller's bearer token. The token file belongs
to the agent; never give the owner's approval credential to an agent.

For one entity's metadata, use the ID returned by search:

```json
{"id":"native:example-id","output":{"fields":["entity.id","entity.name","entity.revision"]}}
```

If the current task needs verbatim evidence, omit `output.fields` and explicitly
increase the budget as necessary. The existing entity content cap still applies;
inspect `content_truncated`. Byte overrides do not remove source-specific caps.

## Measurement and limits

Measured snapshot from `scripts/e2e_communication.py` on the implemented feature:

| Status response in the synthetic fixture | UTF-8 bytes |
| --- | ---: |
| Previous full discovery (`section=all`) | 7,855 |
| Default compact discovery (`section=session`) | 1,200 |
| Reduction for this response | 84.7% |

Rerun `python3 scripts/e2e_communication.py ./bin/crm` after building the binary.
The script checks the default handshake, focused CLI and HTTP reads, explicit
budget overrides, oversized-read errors and rejection of output controls before
writes. The full verification suite also exercises the controls over stdio MCP.
Fixture sizes can change with capabilities, roles and policy configuration.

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

## Safe opportunity edits and MCP discovery

For an existing opportunity, prefer `crm_save_opportunity` with `op=patch`:

```json
{
  "op": "patch",
  "key": "stable-intent-key",
  "target": {"id": "existing-opportunity-id", "version": 3},
  "changes": {"stage": "qualified", "next_action": "Confirm requirements"}
}
```

Read the current version first (request `items.version` or a full record).
Patch runs inside the write transaction, preserves omitted fields, and uses the
same scope, visibility, link-validation, ownership and pricing gates as save.
A stale version conflicts; retrying the same key and intent returns its receipt,
unless visibility or permissions have since been revoked. Do not retry a rejected
financial edit under a new key until you have checked current state.

To clear an optional string use `""`; clear lists with `[]` and custom fields with
`{}`. Supplied arrays and the `fields` object replace those entire values, rather
than recursively merging them. Required fields still cannot be cleared. Zero is
an explicit monetary update; null, duplicate change keys and noncanonical field
names are rejected. With line items present, catalog pricing controls the total.
To remove them and clear the amount, explicitly set `line_items: []`,
`products: []` and `amount_minor: 0` together.

The existing default `save` remains a full replacement except for its documented
omitted-amount preservation. Never pass a compact list summary to that operation.
For exact bounded lookups, `crm_list_opportunities` accepts `ids` (at most 100)
with normal visibility and output projection; IDs cannot be combined with priority
ranking.

MCP `tools/list` and status capability discovery now omit tools with no relevant
allowed scope and retain module gates, including in the remote proxy. Multi-operation
tools still enforce their individual scopes at call time; listing a tool never
permits all its operations. Reconnect MCP after changing policy to refresh the
advertised list. The shared structured result envelope is unchanged, but repetitive
per-tool `outputSchema` declarations are omitted.

Measure your actual role preset with `python3 scripts/measure_mcp.py PATH_TO_CRM
--output PRIVATE_REPORT.json`. It measures compact UTF-8 JSON bytes, not tokenizer
counts or billed usage. Discovery savings vary by granted scopes; broad agent roles
legitimately retain more tools.

Measured on December 7, 2026 with isolated `agent-full` presets and the same
`measure_mcp.py` against the published v0.23.0 binary and this implementation:

| Role preset | v0.23.0 bytes | Updated bytes | Reduction |
| --- | ---: | ---: | ---: |
| lead_gen | 70,767 | 62,732 | 11.4% |
| sales | 70,767 | 61,338 | 13.3% |
| crm_manager | 70,767 | 62,616 | 11.5% |
| owner approver | 70,767 | 15,130 | 78.6% |

These include the new patch and exact-ID input definitions. They measure discovery
payloads, not live model performance, inference charges or provider caching.
