# Implementation status — alpha 0.5

Primary client: AI agents. Product language: English. Optional browser console:
inspection/debugging, not a prerequisite for operation.

Implemented: native Markdown brain; configurable read-only external Markdown;
source IDs/revisions; diagnostics; SQLite opportunities with version preconditions;
next action/date; immutable drafts; shared machine tool contract; native stdio MCP
using the official Go SDK; JSON stdin/stdout CLI calls; local HTTP tool routes;
capability discovery; paginated reads; bounded entity context; structured recovery
errors; atomic actor-scoped command replay for opportunity/draft writes;
authenticated principals with tool scopes; fail-closed allow/deny/require-approval
evaluation; successful SQLite mutation audit; transactional schema upgrades through v4;
native canonical tasks with revision checks; explicit read-only JSON task bridge;
durable agent-pull draft jobs with leases, fencing, due dates, bounded retry/backoff,
terminal failures and canonical-task revalidation; real HTTP/CLI/MCP E2E tests; evidence-backed reasoning briefs and saved agent
assessments; transparent next-action priorities; currency-separated pipeline
analytics; four active versioned proactive playbooks; durable signals and
acknowledgments; workspace-wide daily reservation/job/signal budgets;
background worker and heartbeat; bootstrap with generated MCP config and private
credentials; optional English console; JSON export; fixtures, verification skill and CI.

Not implemented: hosted GrokBot installation; external brain writer; direct ops_store/vault_tasks
adapter; source indexing; outbound executor; approval grants; native-file idempotency;
per-record authorization; model-vendor invocation inside the CRM (reasoning belongs
to the host; evidence-backed extraction assessments are supported);
restore/import; remote authentication; multi-tenant isolation.

The capability boundary currently denies external writes and all sends. Supported
local operations are headless; no human approval or UI interaction is needed.
Future automation must obey configured policy and return auditable outcomes.

Remaining provider limits: path-based identity fallback, no rename reconciliation
without IDs, full scans, 1 MiB input note limit, no performance claims. External knowledge remains authoritative; submitted insight quotes are stored
with their source revisions in the private SQLite workspace. Native editing is currently via a local editor;
creation and retrieval work through tools. Source text is preserved in its language.

Host handoff: register generated MCP config and enable the GrokBot reasoning
heartbeat described in GROKBOT.md. Next: live canonical-task adapter integration, then
receipt-based external execution with unknown-outcome handling. The JSON snapshot
bridge is not a validated live task-system connector. Native-file idempotency, complete audit coverage,
approval grants and scoped source/record authorization remain open. See PRD.md for requirements, not claims.
