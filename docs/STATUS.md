# Status — alpha 0.30

What exists today. History of each release is in the [CHANGELOG](../CHANGELOG.md);
what is planned is in the [PRD](PRD.md).

The [delivery roadmap](ROADMAP.md) tracks the next operational milestones.
Available in v0.19.0: `setup --profile agent-full` enables all modules for
any MCP runtime; `doctor --require-profile agent-full` checks configuration readiness.
Release E2E is separate from live-host acceptance. See
[complete profile](AGENT-FULL-PROFILE.md).

Host routines have a documented [operating contract](AGENT-OPERATIONS.md) and an
optional deterministic coordinator. Source connectors, scheduler registration and
live pilot acceptance must be provided and verified by the host; they are not
automatically activated by CRM setup.

## v0.30.0 — 2026-12-12

[Release notes](releases/v0.30.0.md) cover indexed recommendations,
weekly census reconciliation, Hermes registry verification and local model
evaluation. Allow for index construction at first open.

## v0.29.0 — 2026-12-12

[Release notes](releases/v0.29.0.md) cover internal stall reviews,
signed email evidence, frozen conversion forecasts and disposable client checks.
Schema 22 is unchanged. Live deployment and pilot acceptance remain separate.

## v0.28.0 — 2026-12-12

[Release notes](releases/v0.28.0.md) cover objective dispatch protection,
relationship evidence, cohort reconciliation, strategy review and encrypted
recovery checks. Schema 22 is unchanged. Live host acceptance remains separate.

## v0.27.0

[Release notes](releases/v0.27.0.md) cover schema 22, decision corrections,
costs, delivery evidence, read-only JSON entities and optional host scripts.
Confirm deployment separately for every runtime.

## v0.26.0

[Decision history, quote reconciliation and commercial guidance](releases/v0.26.0.md) are available. Production pilot evidence remains separate.

## v0.25.1

Structured call records, versioned playbooks, proposal documents with exact-payload
approval, coaching follow-through and temporal win-score backtesting are included.
Database schema is 20. Host connectors and sends are not activated by the release;
retrospective calibration does not establish live model performance.
See [release notes](releases/v0.25.1.md) and the
[upgrade prompt](../prompts/upgrade-v0.25.1-and-validate.md).

## v0.24.1

Safe explicit opportunity patches preserve omitted fields with version and scope
checks. CLI help/version work without workspace storage. The owner console uses
bounded pages with exact opportunity titles; MCP discovery filters by permissions
and omits repetitive response schemas. Schema remains 19.
See [release notes](releases/v0.24.1.md) and the
[upgrade prompt](../prompts/upgrade-v0.24.1-and-validate.md).

## v0.23.0

Adds scoped historical recording and reconciliation without send authority,
explicit-zero financial intent, unknown-outcome replacement guards, and repeatable
read-only second-brain integration verification. Schema remains 19.
See [release notes](releases/v0.23.0.md) and the
[upgrade prompt](../prompts/upgrade-v0.23.0-and-validate.md).

## v0.22.0

Released source includes follow-up evidence, scoped triage and panel (schema 19),
read-only host deadline checks and missing-storage guards for services and workers.
Protocol, portable adapter contract, pilot and ablation tools are included; real
runtime acceptance and the four-week pilot remain separate gates.
See [upgrade notes](releases/v0.22.0.md) and [guide index](INDEX.md).

## Works today

| Area | Capability | Guide |
|---|---|---|
| Agent surface | 20 MCP tools (17 with default modules) + 3 resources, JSON CLI, loopback HTTP; idempotent writes with keys | [REFERENCE](REFERENCE.md) |
| Connectors | None inside by design — agent runtimes (Composio etc.) ingest transcripts and write via tools; pipeline guide | [CONNECTORS](CONNECTORS.md) |
| Communication | Compact session discovery, selective reads, 16 KiB default read budget, compact machine JSON, event-driven operating protocol | [COMMUNICATION](COMMUNICATION.md) |
| Knowledge | Native Markdown brain or read-only external brain; stable IDs; cached scans | [ADOPTION](ADOPTION.md) |
| Pipeline | Owner-defined pipelines, open/won/lost stages, typed custom fields, post-sale pipelines, date alerts | [SCHEMA-AND-REALTIME](SCHEMA-AND-REALTIME.md) |
| Follow-through | Sources, exact-quote commitments, planned and scheduled actions, payload-bound approval, single dispatch, receipts, fulfillment report | [FOLLOW-THROUGH](FOLLOW-THROUGH.md) |
| Sales loop | First-class call records over transcripts (participants, outcome, summary) joined to commitments and conversation reviews; versioned sales/SDR/outbound playbooks with evidence refs and explicit activation; proposal documents rendered from approved quotes with payload-bound approval and send/answer receipts | [SALES-LOOP](SALES-LOOP.md) |
| Open protocol (draft) | Commitment & Receipt Protocol 1.0.0-draft specification, separate from the product, with fictional worked examples; name pending owner decision | [PROTOCOL](PROTOCOL.md) |
| Approval modes | `approval` (default: the owner approves each message with a key no agent holds, in the owner console) or `autonomous` (agents send within contact rules, `always_ask` channels excepted); legacy chat approval as opt-in | [APPROVAL-MODES](APPROVAL-MODES.md) |
| Accounts | Duplicate detection (email, phone, website, name), explicit audited merge that repoints CRM references, headquarters/branch hierarchy with pipeline rollup | [ACCOUNTS](ACCOUNTS.md) |
| Multi-agent | Roles, owners, handoffs, person/team/own visibility, scoreboards, event wake-ups | [PEOPLE-AND-TEAMS](PEOPLE-AND-TEAMS.md) |
| Privacy | Access levels, confidential scope, per-agent brain projections, read audit, LGPD export/erase, isolated mode | [PRIVACY-AND-ISOLATION](PRIVACY-AND-ISOLATION.md) |
| Adoption | Checksum-verified installer for released binaries, import with suggested schema, shadow divergence report, coexistence shim | [ADOPTION](ADOPTION.md) |
| Outbound | Contact hours, caps, spacing, opt-outs, human takeover, list checks | [OUTBOUND-AND-LEARNING](OUTBOUND-AND-LEARNING.md) |
| Learning (module off by default) | Message performance, A/B tests, ICP and fit, win likelihood per open deal with out-of-sample backtest calibration, conversation reviews with coaching follow-through tracking, benchmark, weekly report | [OUTBOUND-AND-LEARNING](OUTBOUND-AND-LEARNING.md) |
| Customers (learning module) | Product catalog, next best offer from co-purchases, NPS surveys due, answers, detractor takeover, NPS reports | [OUTBOUND-AND-LEARNING](OUTBOUND-AND-LEARNING.md) |
| Revenue (module off by default) | Line items with catalog prices and discounts, MRR, versioned quotes with discount approval and acceptance receipts, weighted forecast with commit/best case, quotas, coverage, risks, weekly snapshots and accuracy, proposal documents | [REVENUE-AND-MARKETING](REVENUE-AND-MARKETING.md) |
| Agent evals | Labeled synthetic transcript cases (`examples/evals/`) replayable against the extraction contract | [examples/evals](../examples/evals/README.md) |
| Marketing (module off by default) | Lead capture with consent, touches from analytics and ad platforms stitched to the person, channel classification, first/last/linear attribution with spend and ROAS, engagement and MQLs, segments, journeys | [REVENUE-AND-MARKETING](REVENUE-AND-MARKETING.md) |
| Owner surface | Owner console (approvals, pipeline, messages, report) and `crm_reports kind=owner`, in en or pt-BR; HTTP has one data path, the scoped tools | [APPROVAL-MODES](APPROVAL-MODES.md) |
| Operations | Encrypted rotated backups, verify/restore, doctor, modules, pt-BR recovery guidance | [BACKUPS](BACKUPS.md) |

## Measured performance

`CRM_VOLUME=1 go test ./internal/crm -run Volume -v` validates actual fixture
counts before reporting timings. On the review machine (December 2026), 50,000
synthetic notes and 20,000 opportunities measured 1.87 s cold scan, 120 ms cached
scan and 151 ms identifier-based subject export. Cache accounting was 50.8 MiB;
the cache has a 128 MiB accounting budget (not a process RSS limit).

Figures depend on hardware and fixture contents. Rerun on the deployment host.

## Boundaries

- No connectors and no LLM client inside: the agent runtime supplies models and
  channels. Receipts are reported by the agent, not verified with the provider.
- External brains and external task snapshots are read-only (except `assign-ids` with
  explicit owner consent).
- One workspace per company. Visibility and projections are organizational
  boundaries for authenticated agents, not encryption; use isolated mode to keep
  agents away from the files.
- Not a hosted multi-tenant service; plain HTTP only on loopback. The owner console
  is reachable from the same machine, or through a trusted tunnel.
- The owner approval key is a file on the host: approvals are only as separate from
  the agents as their access to that file. Use isolated mode for a hard guarantee.
- Learning findings are associations within your own data and need minimum samples.
- Win scores are heuristic estimates, not calibrated forecasts; measure them
  with `crm_learning op=calibration` before trusting the numbers.
- A merge repoints this CRM's references; it does not edit brain notes.

## Usage observability — v0.20.0

`crm_status section=usage` adds caller-scoped usage, audit-scoped workspace aliases,
allowlisted outcome/operation counts, mean/max processing latency, worker cycles
and observed tool adoption. No payloads are recorded. Private collection is
available through `scripts/export_usage.py`; see [usage observability](USAGE-OBSERVABILITY.md).
This requires a new binary and does not backfill v0.19.0 activity.

## v0.21.0: relationship and product intelligence foundations

The next increment adds generic catalog metadata and reads, caller-visible customer
product history, an evidence-linked relationship source summary, and explicit
association-based recommendation scores with null purchase probabilities. It does
not infer personality, prove delivery from a won deal, or offer calibrated predictions.
See [design and implemented boundaries](RELATIONSHIP-AND-PRODUCT-INTELLIGENCE.md).

The next development increment also adds `crm_reports kind=commercial`, with
customer economics, cohort/stage conversion, process review suggestions and
permission-gated recorded ad spend. Complete CAC and predicted LTV remain explicitly
unavailable without their required data. See [commercial analytics](COMMERCIAL-ANALYTICS.md).

## Unit economics development increment

Immutable declared full period CAC snapshots and finite-horizon contribution LTV scenarios are available through structured tools. See [UNIT-ECONOMICS.md](UNIT-ECONOMICS.md). These snapshot inputs remain caller-declared and the scenario endpoint is not a calibrated prediction. The separate imported-evidence and forecast endpoints are described below. No automatic provider collection is added.

## Automatic reconciliation and calibrated LTV increment

Available in v0.21.0: immutable imported financial evidence,
exact expense/control and daily acquisition census reconciliation, snapshot
comparison, and finite-horizon contribution forecasts with frozen temporal
training/calibration/test splits, baseline/error/coverage gates and abstention.
See [RECONCILIATION-AND-LTV-FORECAST.md](RECONCILIATION-AND-LTV-FORECAST.md).
Provider confirmation and live-population calibration remain separate acceptance
steps; synthetic E2E does not establish production model quality.

## Financial source and model quality foundations

Available in v0.21.0: [pinned financial source adapter and frozen LTV monitoring](REAL-DATA-AND-LTV-MONITORING.md).
Imports use explicit private manifests, immutable Git commits and normal CRM
financial permissions. Monitoring excludes overlapping cohorts and does not
retrain on evaluation labels. Real-source data gaps remain unknown; retrospective
calibration does not establish production performance.

## Commercial history foundation

Available in v0.21.0: [immutable commercial events](COMMERCIAL-EVENTS.md) with
source-backed payment/delivery facts, correction/reversal limits, catalog snapshots,
historical-contact privacy, read auditing and subject erasure. Provider verification,
entitlement accounting and complete acquisition/contribution exports remain separate.

## Relationship profile foundation

Available in v0.21.0: [source-backed relationship observations](RELATIONSHIP-OBSERVATIONS.md)
with conflicts, expiry, declared preferences, host model provenance and corrections.
No speculative personality inference, automatic contact permission or semantic
verification of host interpretations. Source/entity visibility and erasure apply.

## v0.21.0: catalog fit rules

`crm_learning op=recommendations` returns owner-configured, evidence-linked
recommendations with explicit missing inputs and blocks. Repeat intents support
renewal, replenishment and expansion across product/service categories. No outreach
or calibrated probability is implied. See [contract](CATALOG-RECOMMENDATIONS.md).

## v0.21.1: agent evaluation records

The [offline evaluator](AGENT-EVALUATION.md) scores explicit repeated host trial
artifacts without model/provider execution. It separates synthetic runs, unknown
outcomes, incomplete costs and reported human judgments from completed record
checks. Real live-model comparison remains pending.

MCP local and isolated proxy servers now report the build version instead of a
stale alpha constant. Tagged packages are checked against the release version.

## Operational pilot reporting

`scripts/pilot_report.py` builds private weekly and journey reports from explicit
host census records and hash-pinned CRM captures. It retains unknown/cancelled
commitments in due denominators, separates policy compliance and missing metrics,
and never treats tool counts or fixtures as commercial success. See
[operational pilot](OPERATIONAL-PILOT.md). No live four-week pilot is claimed.

## Follow-up closure and identity triage

[Follow-up tasks, triage and panel](FOLLOWUP-TRIAGE-PANEL.md) add explicit
per-item closure evidence/reasons, a scoped identity queue and a computed
operational report. Unavailable task statistics are omitted. Schema 19 requires
a matching pre-upgrade backup for rollback to older binaries. These changes do
not activate host ingestion, daily digest delivery or provider confirmation.

## Operational deadline checks and storage failures

The existing host coordinator now has explicit read-only deadline monitoring via
`agent_ops.py health`, with stable alert IDs and unknown/not-configured statuses.
Host scheduling and alert delivery still require configuration and receipts.
Missing workspace/brain roots fail rather than creating replacement storage or
returning successful empty business results. See [operating contract](AGENT-OPERATIONS.md).
