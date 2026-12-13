# Roadmap: trustworthy commercial operations by AI agents

Updated 2026-12-13. This is the delivery roadmap; [STATUS](STATUS.md) describes
implemented capabilities and [PRD](PRD.md) retains the original requirements.
Phases below are ordered by dependency, not promised calendar dates. The owner
controls deployment, spending, data access and outbound authority.

## Outcome and measurement

North star: confirmed actionable commitments fulfilled on time, within policy,
with evidence, divided by all confirmed actionable commitments due in the period.
Report unknown outcomes, exclusions and sample size separately. Also measure
conversion, human interventions per completed task, incident rate, latency, and
model/provider cost per verified result. Never substitute tool-call counts for value.

## Commercial intelligence increments

Version targets are planning labels. Each increment also needs the operational
evidence below before claiming live effectiveness.

v0.26.0 adds scoped next-action review, declared channel guidance, buying links,
contribution and payback scenarios. The [offline strategy review](STRATEGY-REVIEW.md)
checks holdouts and four-week coverage. Provider verification, controlled live
exposure, multi-runtime acceptance and four weeks of operations remain open. See the [P0 contract](SALES-DECISIONS.md).

| Priority | Target | Scope and acceptance |
| --- | --- | --- |
| P0 | 0.26 | Ordered purchases and mature 30/60/90/180-day cohorts with uncertainty. Reject reversed, simultaneous and duplicate support. Measured 10k/100k/1M deals. Indexed targeted open-deal lookup and tested department conflicts. Won-cohort work remains linear. |
| P0 | 0.27 | Persist scoped decisions and reported results with replay protection. Model and strategy versions plus exact quote reconciliation implemented. Policy versions, scoped costs and append-only reporter corrections implemented. Next, verify independent provider receipts. |
| P1 | 0.28 | Relationship memory with evidence, expiry and contradiction handling. Active declarations now override inferred patterns across short windows. [Resolution states and expiry](RELATIONSHIP-OBSERVATIONS.md) tested on synthetic fixtures. Live acceptance pending. |
| P1 | 0.29 | Rank action, product, channel and timing including waiting. Scoped commitment review dates and stale evidence holds implemented. Compare segmented predictions against a temporal baseline and abstain on sparse data. |
| P1 | 0.30 | Cohort LTV, marginal CAC, payback, attribution and gross profit scenarios. Daily census and ledger contribution checks implemented. Validate with an authoritative financial export. |
| P2 | 0.31 | [Declared buying roles and introductions](RELATIONSHIP-OBSERVATIONS.md) implemented. Synthetic tests cover changed employers, namesakes, contradictory offers and private evidence. Live acceptance pending. |
| P2 | 0.32 | [Versioned holdout and rollback review](STRATEGY-REVIEW.md) implemented. Controlled exposure and host rollback evidence pending. |
| P2 | 0.33 | [Objective leases and internal stall review](AGENT-OPERATIONS.md) implemented. Verify concurrent claims and retries with independent host receipts before claiming duplicate prevention. |
| P2 | 0.34 | Native, two Markdown layouts and a JSON projection exercise rename, linked deal replay and encrypted restore over MCP. Live certification on each host remains open. |
| P3 | 1.0 | Publish compatibility and recovery evidence plus a four-week pilot with overdue commitments, interventions, cost and outcome coverage. |

## Delivery sequence

| Phase | Deliverable | Acceptance evidence | State |
| --- | --- | --- | --- |
| R1: Complete agent profile | Explicit all-module setup, existing-brain mapping, canonical task authority, strict readiness, generated MCP config and owner separation | Native and two external layouts through real CLI/MCP/HTTP; immutable external fixtures; missing/stale sources fail | First increment implemented; live host acceptance pending |
| R2: Four-week operational pilot | Three journeys: lead to meeting; meeting to proposal/decision; closed-won to follow-up/NPS. Named owner, approved recipients and bounded budget | Weekly denominator-based report; record every intervention, failure, unknown outcome and actual cost | Weekly census reconciliation implemented. Four-week live acceptance pending |
| R3: Agent evaluation harness | Versioned commercial scenarios, expected state/evidence and prohibited actions; model/prompt/skill versions; repeated trials | Compare at least two runtime/model configurations; deterministic state graders plus sampled human judgments; publish synthetic results and variance | [36 local model trials](AGENT-EVALUATION.md#local-stage-classification-trial) recorded. Human sampling, usage costs and end-to-end host trials pending. |
| R4: Goal-driven proactive planning | Goals become bounded plans with dependencies, priorities, evidence, expiry and stop conditions; replan when source state changes | Stalled deal, conflicting commitments, revoked authority and budget exhaustion journeys; no action based on stale evidence | [Internal stall review](AGENT-OPERATIONS.md) tested with synthetic evidence. Runtime adoption and R3 regression gates remain open |
| R5: Provider-confirmed execution | Host-side receipt/reconciliation adapters for one selected channel first; no mandatory connector in CRM core | Simulate provider timeout after success, duplicate webhook and revocation; distinguish agent-reported from provider-confirmed receipts | Signed email verifier contract and synthetic reconciliation tested. Live channel selection and independent verifier deployment pending |
| R6: Portable second-brain contracts | Versioned adapter conformance: namespaced IDs, revisions, incremental cursors, rename/delete reconciliation, freshness and explicit writer authority | Same journey on native memory, two Markdown layouts and one independently implemented adapter; no implicit task duplication | [JSON adapter](JSON-BRAIN.md) and four-layout entity journey implemented. Independent runtime acceptance pending. |
| R7: Reliable commercial learning | Forecast calibration, uncertainty and minimum sample gates; controlled playbook experiments | Compare against a simple baseline on held-out outcomes; report calibration, conversion, cost and uncertainty; no causal claims from correlation | [Frozen forecast scoring](STRATEGY-REVIEW.md) implemented. Mature live outcomes and verified costs pending. |
| R8: Unassisted installation and operation | Runtime registration, scoped credentials, supported-version matrix, backup/restore, recoverable upgrades and diagnosis | New operator completes install and a journey without maintainer help; upgrade/rollback and restored-workspace acceptance | [Codex tool journey and Claude Code connection](MCP-REGISTRATION-PLAN.md) exercised on v0.28.0. [Hermes registry journey](../adapters/hermes/README.md) exercised on v0.29.0. Independent operator and live model acceptance pending. |

R3 evaluation is continuous, not a one-time benchmark. A production failure becomes
a sanitized regression case. Security, privacy, idempotency and source authority are
release gates for every phase. Host trials require explicit authorization for any
real message; synthetic E2E never sends to a real provider.

## R1 implementation checklist

- [x] `crm setup --profile agent-full` enables all eight known modules explicitly.
- [x] Preserve approval mode, role scopes, owner-key separation and external task authority.
- [x] Reuse `--brain-config` for arbitrary approved mappings; provide a People/Companies template.
- [x] `crm doctor --require-profile agent-full` rejects empty/diagnostic scans,
  unstable path identities, duplicate identities, disabled modules and stale task sources.
- [x] Report configuration readiness separately from runtime, backup and wake configuration.
- [x] Extend the existing verification command with synthetic profile E2E.
- [ ] Register generated MCP configuration in the actual chosen runtime and verify its identity.
- [ ] Confirm an existing entity and canonical task through the live connection, read-only.
- [ ] Verify host model use, supported wake integration and one approved sandbox connector flow.
- [ ] Measure a backup restore and first pilot journey in the target environment.

A module being enabled does not supply product data, a model, a connector, a backup
key or an external task exporter. It does not authorize autonomous sending. Native
empty memory is provisioned successfully but remains unready until its first entity.
The profile does not rewrite an existing workspace or change an existing brain's IDs.

## Next increments

The [relationship and product intelligence design](RELATIONSHIP-AND-PRODUCT-INTELLIGENCE.md)
details the requested expansion of R4/R7: evidence-backed person briefs, richer
catalog and customer product history, explainable next-product recommendations,
then calibrated prediction when sufficient outcomes exist. I1/I2 establish the
data foundations; I3/I4 retain the R3 evaluation gates. An initial development increment now provides catalog metadata, visible quote/product
history, relationship source summaries and explicit association evidence. The rest
remains planned work; none is an installed v0.20.0 capability. Start with immutable product history and useful
relationship observations rather than promising unsupported purchase probabilities.

1. Complete R1 live acceptance using [Complete agent profile](AGENT-FULL-PROFILE.md).
2. Turn the three R2 journeys into labeled R3 scenarios, retaining failures and costs.
3. Add R4 planning and the first R5 reconciliation adapter only after their evaluation
   cases and permission boundaries are defined.
4. Expand adapters and calibrated learning from demonstrated pilot needs.

Related: [MCP registration plan](MCP-REGISTRATION-PLAN.md),
[communication protocol](COMMUNICATION.md), [task authority](TASKS-AND-SCHEDULER.md).

## Commercial analytics increment

Merged in PR #25: [commercial analytics](COMMERCIAL-ANALYTICS.md)
for visible customer economics, explicit cohort conversion, stage diagnostics and
optional workspace ad spend. Declared acquisition cost snapshots and margin/retention
scenarios are implemented below. Import-control reconciliation and gated LTV
forecasts are the next implemented increment described below. Provider-level ad
performance and provider-confirmed census retrieval remain planned. No module is enabled on an installed workspace by these changes.

## CAC and LTV increment

Merged in PR #26: itemized acquisition allocations across all expense categories, explicit completeness/census reconciliation references, immutable corrections, full period CAC, finite-horizon LTV assumptions and LTV/CAC through CLI/MCP/HTTP. Next: reconcile census automatically with authoritative commercial events; record payments/refunds and actual margin; estimate cohort retention and uncertainty. See [UNIT-ECONOMICS.md](UNIT-ECONOMICS.md).

## Automatic reconciliation and calibrated LTV increment

Merged in PR #27: immutable imported financial evidence,
exact expense/control and daily acquisition census reconciliation, snapshot
comparison, and finite-horizon contribution forecasts with frozen temporal
training/calibration/test splits, baseline/error/coverage gates and abstention.
See [RECONCILIATION-AND-LTV-FORECAST.md](RECONCILIATION-AND-LTV-FORECAST.md).
Provider confirmation and live-population calibration remain separate acceptance
steps; synthetic E2E does not establish production model quality.

## Real-data integration and LTV quality increment

Implemented: explicit pinned GitHub/local Git financial source adapter, private
Markdown readiness audit, validated structured evidence imports, retry-stable keys,
and frozen-model monitoring on later compatible cohorts. Drift, sample size,
feature support, observation/model staleness and retrospective provenance are
reported through CLI/MCP/HTTP. See [source and monitoring contract](REAL-DATA-AND-LTV-MONITORING.md).

Real-population readiness is a host acceptance gate: operational opportunities and
quotes do not supply full acquisition costs, first-ever census or contribution.
Do not mark R7 complete until authoritative outcomes exist and live evaluation is
recorded. This increment does not complete I1–I4, provider-confirmed execution,
portable non-Markdown adapters or the four-week operational pilot.

## Immutable product journey increment

Implemented for v0.21.0: [commercial events](COMMERCIAL-EVENTS.md)
for requests, contracts, payments, delivery and bounded cancellation/refund facts,
with source proofs, stable external IDs, correction chains and price/catalog
snapshots. Legacy quotes and won opportunities are not silently backfilled.
Generic goods, subscriptions, projects and education journeys run through all
three transports. Product eligibility, fulfillment-specific entitlements,
fulfillment-specific entitlements and calibrated next-purchase ranking remain separate
I1–I4 work; a commercial event is not a complete financial census.

## Relationship observation increment

Implemented for v0.21.0: [relationship observations](RELATIONSHIP-OBSERVATIONS.md)
with explicit declared/observed/inferred basis, exact source proof, model provenance,
expiry, contradictions and immutable corrections/retractions. A declared preference
can guide preparation; source frequency cannot. Supported observations survive
explicit identity merges without rewriting original payloads. Semantic interpretation
remains the host's responsibility. Response direction, reliable response-rate/latency
measurement and calibrated next-offer predictions remain separate work.

## Catalog fit recommendation increment

Implemented for v0.21.0: owner-configured eligibility rules for
complement, upgrade, renewal, replenishment and expansion over source-backed paid
facts. Visible refunds, missing profile/availability, timing, capacity, detractors
and open opportunities are handled explicitly. See [catalog recommendations](CATALOG-RECOMMENDATIONS.md).
Scores express owner rule priority, not calibrated purchase probability. Fulfillment
entitlements, consumption, controlled exposures and temporal next-purchase model
validation remain pending; this is the deterministic I3 foundation.


## Deployment and remaining acceptance

Use the [v0.30.0 upgrade acceptance prompt](../prompts/upgrade-v0.30.0-and-validate.md)
for the next host rollout. Track each installation separately. Record the
release digest, test date, host type and private evidence reference for each
step. Treat missing evidence as pending.

| Step | Evidence required to proceed |
| --- | --- |
| Recovery | Match the sealed snapshot to an independent digest. Follow the [owner recovery drill](BACKUPS.md) and restore with the matching old binary in isolation. Compare IDs, counts, task authority and source mappings. Offline verification alone cannot clear this step. |
| Migration rehearsal | Open a disposable restored copy with the target binary. Measure disk use and lock time, check the offer index and replay without duplicates. Keep the original snapshot and old binary for rollback. |
| Production | Confirm host authorization and snapshot freshness. Repeat recovery if the snapshot changes. Verify the running version over MCP, one supervised worker, advancing heartbeat, unchanged permissions and read-only sources. Stop on divergence. |
| v1.0 review | Link the [pilot report](OPERATIONAL-PILOT.md) for four elapsed weeks and the host compatibility matrix. Include failed and unknown outcomes, interventions, costs and outstanding evidence below. Publish only sanitized aggregates. |

Code tests, release checks and a live runtime trial are
separate evidence. This rollout does not close every phase above: R2 requires real
elapsed pilot time; R3 needs two actual model/runtime trial configurations; R4/R5
remain dependency-gated; R6 needs independent host acceptance of the JSON adapter;
R7 needs authoritative mature outcomes and controlled exposure evaluation. I1–I3
still need richer fulfillment/consumption and interaction outcome evidence. Keep
those items open rather than substituting configuration flags or synthetic data.

## R3 evaluation records foundation

Available in v0.21.1: [offline agent evaluation](AGENT-EVALUATION.md) compares
versioned, hash-pinned repeated trial artifacts with deterministic state/policy
checks, missing/unknown denominators, latency variance, interventions, costs and
reported human reviews. Its synthetic binary fixtures are not model trials. The
bundled cases are minimal state checks, not complete operational journeys. R3
remains open until real runtime/model runs, independently reviewed captures and
pilot-derived commercial scenarios are evaluated.

The [v0.21.1 patch upgrade prompt](../prompts/upgrade-v0.21.1-and-validate.md)
adds exact local/proxy MCP version acceptance and distinguishes a binary update
from activation of an owner-requested complete profile.

## R2 operational pilot reporting foundation

Implemented: [private pilot reporting](OPERATIONAL-PILOT.md) from a bounded host
census and pinned CRM commitment captures, with weekly/journey denominators,
unknown and cancelled outcomes, exclusions, policy reviews, incidents, interventions,
latency and separate-currency costs. The helper reuses evaluation artifact validation
and is included in the real-binary E2E batch. Confirmation and cost completeness
remain host-reported; empty/synthetic/incomplete input cannot claim live acceptance.
This does not close the four-week pilot, native runtime isolation, provider receipt
confirmation, independent adapters or the remaining financial/model data gates.

The 0.33 synthetic CLI test races two scoped agents on one objective and checks replay and reconciliation. Live host forwarding and provider evidence remain pending.
