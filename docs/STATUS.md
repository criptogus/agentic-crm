# Implementation status — alpha 0.3

Primary client: AI agents. Product language: English. Optional browser console:
inspection/debugging, not a prerequisite for operation.

Implemented: native Markdown brain; configurable read-only external Markdown;
source IDs/revisions; diagnostics; SQLite opportunities with version preconditions;
next action/date; immutable drafts; shared machine tool contract; native stdio MCP
using the official Go SDK; JSON stdin/stdout CLI calls; local HTTP tool routes;
capability discovery; paginated reads; bounded entity context; structured recovery
errors; atomic actor-scoped command replay for opportunity/draft writes;
authenticated principals with tool scopes; fail-closed allow/deny/require-approval
evaluation; successful SQLite mutation audit; v1-to-v2 schema upgrade; optional English console; JSON export; fixtures, verification skill and CI.

Not implemented: hosted GrokBot installation; external brain writer; external task
adapter; source indexing; scheduler; outbound executor; approval grants; native-file idempotency;
per-record authorization; LLM extraction;
restore/import; remote authentication; multi-tenant isolation.

The capability boundary currently denies external writes and all sends. Supported
local operations are headless; no human approval or UI interaction is needed.
Future automation must obey configured policy and return auditable outcomes.

Remaining provider limits: path-based identity fallback, no rename reconciliation
without IDs, full scans, 1 MiB input note limit, no performance claims. External
content is not persisted in SQLite. Native editing is currently via a local editor;
creation and retrieval work through tools. Source text is preserved in its language.

Next: canonical task references and durable scheduler, then receipt-based execution
with unknown-outcome handling. Native-file idempotency, complete audit coverage,
approval grants and scoped source/record authorization remain open. See PRD.md for requirements, not claims.
