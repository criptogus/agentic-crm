# Implementation status — alpha 0.9

Primary client: AI agents. Product language: English. Optional browser console:
inspection/debugging, not a prerequisite for operation.

Implemented: native Markdown brain; configurable read-only external Markdown;
source IDs/revisions; diagnostics; SQLite opportunities with version preconditions;
next action/date; immutable drafts; shared machine tool contract; native stdio MCP
using the official Go SDK; JSON stdin/stdout CLI calls; local HTTP tool routes;
capability discovery; paginated reads; bounded entity context; structured recovery
errors; atomic actor-scoped command replay for opportunity/draft writes;
authenticated principals with tool scopes; fail-closed allow/deny/require-approval
evaluation; successful SQLite mutation audit; transactional schema upgrades through v5;
native canonical tasks with revision checks; explicit read-only JSON task bridge;
durable agent-pull draft jobs with leases, fencing, due dates, bounded retry/backoff,
terminal failures and canonical-task revalidation; real HTTP/CLI/MCP E2E tests; evidence-backed reasoning briefs and saved agent
assessments; transparent next-action priorities; currency-separated pipeline
analytics; four active versioned proactive playbooks; durable signals and
acknowledgments; workspace-wide daily reservation/job/signal budgets;
background worker and heartbeat; bootstrap with generated MCP config and private
credentials; optional English console; JSON export; fixtures, verification skill and CI.

Alpha 0.6 (follow-through and multi-agent): agent-recorded sources with SHA-256
revisions and dedupe; commitments (us/them, due, confidence) whose quotes must match
recorded sources, opportunities or entities, deduplicated across agents; manual
resolution with evidence; planned actions with payload hashes; owner-configurable
auto-approve channels and approval expiry; approvals bound to the exact payload and
refused to the planning agent; single-attempt dispatch tokens; delivered/failed/unknown
outcomes with receipts, unknown locked until reconciled; automatic commitment
fulfillment from delivered receipts; fulfillment report with on-time rate and an
attention list; role presets (lead_gen, sdr, sales, crm_manager, approver, worker);
opportunity owner with self-or-manager write rule and handoff; per-agent tokens and
MCP configs from bootstrap; schema v5. The CRM contains no connectors by design:
ingestion and delivery are performed by the host agent.

Alpha 0.7: owner-configured pipelines with open/won/lost stage categories (default
pipeline preserved), typed custom fields with required/enum/money validation and
derived categories; account pipelines for post-sale; date-field alert signals;
filtered event cursor with 30-second long-poll and loopback webhooks delivered by the
worker; per-opportunity and per-entity timeline; recorded stage transitions with
dwell-time history; schema v6. Not a forecast; history begins at v6.

Alpha 0.8: agent principals with person, team and own/team/all visibility (role
defaults; legacy policies unchanged); visibility filtering of opportunities and
everything attached to them in reads, reports and command references; private, team
and shared sources; recorded owner changes shown as handoffs; scoreboards per agent,
person or team; crm_directory; bootstrap person/team; schema v7. Event metadata and
brain entities are not visibility-filtered.

Alpha 0.9: consistent snapshot backups (VACUUM INTO) with config, policy and native
brain, encrypted with age to owner public keys; checksummed manifests; daily, weekly
and monthly rotation; worker schedule; verify and restore into a new workspace with
integrity check; backup status and host-reported upload receipts checked by size and
SHA-256; backup-operator skill for Dropbox, OneDrive and Google Drive. The CRM never
uploads; schema v8.

Not implemented: forecasting; custom objects beyond opportunity fields; account hierarchy; record merge workflow; import from other CRMs; hosted GrokBot installation; provider-side receipt verification (receipts are host-reported); approval relay implementation (owner-side, outside the CRM); external brain writer; direct ops_store/vault_tasks
adapter; source indexing; outbound executor; native-file idempotency;
per-record authorization; model-vendor invocation inside the CRM (reasoning belongs
to the host; evidence-backed extraction assessments are supported);
import; remote authentication; multi-tenant isolation.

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
