# Implementation status — alpha 0.2

Primary client: AI agents. Product language: English. Optional browser console:
inspection/debugging, not a prerequisite for operation.

Implemented: native Markdown brain; configurable read-only external Markdown;
source IDs/revisions; diagnostics; SQLite opportunities with version preconditions;
next action/date; immutable drafts; shared machine tool contract; native stdio MCP
using the official Go SDK; JSON stdin/stdout CLI calls; local HTTP tool routes;
capability discovery; paginated reads; bounded entity context; structured recovery
errors; optional English console; JSON export; fixtures, verification skill and CI.

Not implemented: hosted GrokBot installation; external brain writer; external task
adapter; source indexing; scheduler; outbound executor; per-agent authorization;
allow/deny/require-approval policy engine; request idempotency; LLM extraction;
restore/import; remote authentication; multi-tenant isolation.

The capability boundary currently denies external writes and all sends. Supported
local operations are headless; no human approval or UI interaction is needed.
Future automation must obey configured policy and return auditable outcomes.

Remaining provider limits: path-based identity fallback, no rename reconciliation
without IDs, full scans, 1 MiB input note limit, no performance claims. External
content is not persisted in SQLite. Native editing is currently via a local editor;
creation and retrieval work through tools. Source text is preserved in its language.

Next: idempotent command/event contract and authenticated agent identity, scoped
policy evaluation, canonical task references and scheduler, then receipt-based
execution with unknown-outcome handling. See PRD.md for requirements, not claims.
