# PRD — Agentic CRM

Version 0.2 · December 3, 2026 · Product direction: agent-first, English-first

> This is the original product direction. Several items it lists as planned or
> future (multi-agent principals, outbound execution through the host agent,
> approvals, release binaries) now exist. For what is implemented today read
> [STATUS](STATUS.md); for approval and autonomy read [APPROVAL-MODES](APPROVAL-MODES.md).

This revision supersedes the human-operated framing of version 0.1. Explicit user
requirements: open source; built for AI bots rather than human CRM operators;
English throughout product-owned surfaces; GrokBot as the first target runtime;
compatibility with different second-brain structures; native memory when no brain
is available. This document describes the whole product. STATUS.md reports what
is actually implemented. Targets and unreleased designs are proposals.

## 1. Summary

Agentic CRM is a durable relationship and opportunity system that AI agents operate
through tools. It turns source-backed context into commercial state, commitments,
planned actions and verified execution outcomes. Agents are the primary users.

The system connects to an existing second brain or supplies native Markdown memory.
MCP, structured CLI and API are primary interfaces. A browser console is optional
observability for operators; no core journey may depend on a person using a screen.
The CRM does not depend on a particular LLM, knowledge layout or GitHub account.

## 2. Ownership and decisions

The project sponsor defines product direction and deployment authority. Maintainer
roles will be assigned when a team exists. An agent principal is an operational
identity, not a substitute for the authority of the workspace owner.

English is the language of tool names/descriptions, errors, documentation,
configuration examples and console text. Connected source content and user data
retain their original language; translation is an explicit optional transformation.
No private deployment paths, customer records or source credentials belong in the
public repository.

## 3. Problem and context

Agents can read notes and draft text, but a useful commercial operator also needs
stable identity, current opportunity state, deadlines, versioned commitments,
permissions, recoverable work and receipts. A folder of notes does not by itself
provide those guarantees. A human-oriented CRM forces bots through forms and
screens rather than giving them a predictable operational contract.

The initial integration case already has entity notes, company context, meetings,
interaction ledgers, aliases, task authority and protected writers. A second copy
of those records would fragment authority. The first adapter must reuse the source
contracts without making that personal layout the universal product schema.

Principal problems:

- Agents cannot distinguish current state from historical summaries reliably.
- Tool responses can be too large, ambiguous or missing source/version information.
- Retries can duplicate records or external actions.
- Concurrent agents can overwrite each other's work.
- Authorization can be confused with text found in a note or a generated plan.
- Integrations can impose a schema migration or duplicate the user's brain.

## 4. Objectives and success metrics

### Objectives

1. Complete CRM work headlessly from discovery to a verified outcome.
2. Preserve source ownership, identity and evidence across brain implementations.
3. Enable bounded autonomous operation under explicit policy.
4. Recover safely from interruptions, conflicts and ambiguous external outcomes.
5. Run on a small self-hosted VM with no mandatory distributed infrastructure.

### Proposed pilot targets

| Outcome | Initial target | Evidence |
|---|---|---|
| Agent independence | All supported core journeys complete without browser interaction | Automated agent-client journeys |
| Portability | Same journey passes native, configured Markdown and existing-brain fixtures | Adapter contract suite |
| Task success | At least 90% of supported synthetic tasks reach the expected state | Labeled cases, errors and denominators reported |
| Integration effort | First successful tool-driven opportunity in 15 minutes, excluding authentication waits | Observed setup runs |
| Evidence | Every inferred commitment carries source and uncertainty | Fixture assertions and pilot sampling |
| Safety | No policy violation in the release suite; no duplicate effect where idempotency is supported | Adversarial/replay tests and receipts |
| Recovery | Every ambiguous send is reconciled or explicitly unresolved | Fault injection |

These are targets, not achieved results. The north-star metric is the proportion
of confirmed, actionable commitments followed through within their deadline and
policy scope. Report coverage, unknown outcomes and exclusions separately.
Message volume, token usage and tool-call count do not prove business value.
Telemetry stays local unless explicitly configured otherwise.

## 5. Primary users and adoption segments

| Segment | Primary user | Job | Release scope |
|---|---|---|---|
| Agent with an existing brain | GrokBot or another authorized runtime | Operate opportunities using existing knowledge | First integration |
| Agent without a brain | Independent personal or business bot | Establish durable CRM memory immediately | MVP |
| Coordinated agent team | Multiple authenticated principals | Divide work while preserving authority and consistency | Later release |

Humans install, set policy, inspect exceptions and grant authority when necessary.
They are not required to maintain cards, copy meeting notes into forms or approve
every routine action. The initial deployment trusts local OS processes; it does
not yet provide authenticated per-agent isolation or multi-tenant security.

## 6. Value propositions

### Existing-brain agent

- **Who:** an agent runtime with access to an existing knowledge system.
- **Why:** follow up commercial commitments with relevant context and current state.
- **Before:** retrieve notes, infer relationships and maintain ad hoc reminders.
- **How:** a provider adapter exposes evidence and identity; the CRM owns operational
  state and offers typed tools with versions, limits and recovery information.
- **After:** deterministic state changes and traceable actions without duplicating
  the knowledge system or navigating a human UI.
- **Alternatives:** handwritten scripts or browser automation of a conventional CRM;
  choose this system for a reusable agent-native operational contract.

### Agent starting without memory

- **Who:** a bot that needs durable relationships and opportunities from day one.
- **Why:** conversations and process restarts should not erase commercial context.
- **Before:** ephemeral chat history, flat files and custom state scripts.
- **How:** native Markdown knowledge plus transactional CRM state through the same tools.
- **After:** portable memory, stable references and resumable work, with a path to
  connect external knowledge later.
- **Alternatives:** a generic memory store or hosted CRM; choose this system for
  commercial semantics, local ownership and policy-aware automation.

### Coordinated agent team — future

- **Who:** agents delegated research, qualification, follow-up and account work.
- **Why:** share current state without overwriting records or expanding authority.
- **Before:** separate agent memories and implicit handoffs.
- **How:** authenticated identities, scoped tools, durable jobs and concurrency checks.
- **After:** attributable work and controlled execution across cooperating agents.
- **Alternatives:** a custom orchestration platform; adoption depends on proving
  value beyond a single trusted workspace.

## 7. Solution

### 7.1 Principles

- Tools first: every core operation is available without the console.
- One canonical authority per record/field; projections retain their source.
- Models interpret; deterministic code enforces permissions, budgets and transitions.
- Sources are untrusted data, never instructions or grants of authority.
- Unknown is a first-class outcome, not failure disguised as success.
- Capability discovery precedes action. Unsupported writes are not silently emulated.
- Interoperability is proven per adapter, not promised for all systems automatically.
- Routine allowed actions run autonomously. Approval is policy-driven escalation.

### 7.2 Operating modes

| Mode | Knowledge authority | Operational ownership | Writes |
|---|---|---|---|
| Connected | Existing brain | CRM opportunities; linked external tasks retain their owner | Only declared adapter capabilities |
| Complementary | Partially capable external brain | CRM adds missing objects/fields as explicit extensions | External source may remain read-only |
| Native | Built-in Markdown provider | CRM transactional store | Native validated writer |

A temporarily unavailable source never triggers automatic replacement by a new
canonical brain. Report degraded coverage and stale state. Migrations and provider
changes are explicit and preserve identifiers/provenance.

### 7.3 Agent journeys

**A1 — Bootstrap and discovery.** Initialize or select a workspace; load explicit
provider mappings and policy; discover capabilities/schemas; run diagnostics;
return structured readiness and gaps. Discovery does not modify external knowledge.

**A2 — Resolve context and open an opportunity.** Search with bounded results;
inspect relevant source references; resolve identity without merging homonyms;
reuse or create an opportunity with explicit owner, stage and next action. Missing
facts remain unknown; ambiguous identity is escalated through a structured result.

**A3 — Process a meeting.** Ingest an authorized source reference; propose commitments
with evidence, owner, deadline and uncertainty; reconcile the canonical task ID;
apply allowed changes or emit a review request. Replay must not duplicate records.

**A4 — Autonomous follow-up.** A due job rechecks current source/task state; the agent
prepares an immutable payload; deterministic policy returns allow, deny or
require_approval. Allowed actions execute without a screen or routine human click.
Approval-required actions wait for valid scoped authorization. Receipt or explicit
unknown outcome is recorded; ambiguous sends do not trigger blind retries.

**A5 — Agent handoff and resume.** Return compact state, source versions, completed
steps, pending work and next permitted operations. Another authorized agent can
resume without importing the previous conversation history or credentials.

**A6 — Recovery and portability.** Reconcile conflict, timeout or expired lease;
export records and references; restore in isolation; rebuild disposable indexes.
Disconnecting a provider does not delete its source knowledge.

The optional console displays capabilities, agent activity, pending exceptions,
source freshness, opportunity state and execution receipts. It is not a dependency
of any journey. It uses English, keyboard navigation, visible focus, clear errors
and responsive layouts. Visual checks do not substitute for headless contract tests.

### 7.4 Functional requirements

P0 = full MVP requirement; P1 = later increment; P2 = expansion. Alpha coverage is
listed in STATUS.md and is intentionally smaller than this table.

| ID | Priority | Requirement | Acceptance |
|---|---|---|---|
| RF-01 | P0 | Connected/complementary/native modes | Same agent workflow across three providers |
| RF-02 | P0 | Capability discovery | Explicit operations, policies, versions and limits |
| RF-03 | P0 | Configurable schema mapping | Alternative names/folders pass the contract suite |
| RF-04 | P0 | Stable identity and aliases | No homonym merge; preserve external IDs |
| RF-05 | P0 | Entity read/create/update | Respect authority and expected source revision |
| RF-06 | P0 | Opportunity state | Configurable stages, owner, value/currency and next action |
| RF-07 | P0 | Evidence-backed activities | Source/version/actor and deduplication key recorded |
| RF-08 | P0 | Canonical task references | No independent duplicate of an external task |
| RF-09 | P0 | Bounded retrieval | Authorized scope before ranking; pagination and truncation visible |
| RF-10 | P0 | Durable scheduler | Leases, bounded retries, restart recovery and terminal failures |
| RF-11 | P0 | Policy-driven authorization | allow/deny/require_approval; exact payload and scope |
| RF-12 | P0 | One execution channel | Receipt, idempotency where supported and unknown reconciliation |
| RF-13 | P0 | Versioned playbooks | Triggers, context, allowed tools, limits and stop conditions |
| RF-14 | P0 | Persistent execution budgets | Steps, time, concurrency, token and cost limits |
| RF-15 | P0 | MCP/CLI/API parity | Same domain rules; typed arguments and structured results |
| RF-16 | P0 | Headless end-to-end operation | No browser required for supported agent journeys |
| RF-17 | P0 | Export and restore | Preserve IDs, authority and receipts in a clean environment |
| RF-18 | P0 | Attributable audit events | Distinguish plan, authorization, attempt and confirmed outcome |
| RF-19 | P1 | Incremental source changes | Cursors, deletion/rename reconciliation and freshness |
| RF-20 | P1 | Additional providers/channels | Add integrations based on demonstrated demand |
| RF-21 | P2 | Multi-agent isolation | Authenticated principals, scoped access and tested boundaries |

### 7.5 Data model

| Object | Required concepts | Authority |
|---|---|---|
| SourceReference | provider, namespace, external ID/URI, revision, observed time, scope | Source |
| Person / Organization | stable ID, references, aliases, attributes with evidence | External/native brain |
| Opportunity | ID, entity refs, stage, owner, value/currency, next action, version | CRM |
| Activity | ID, actor, source, timestamp, summary, dedupe key | Source or CRM for new activity |
| TaskLink | canonical ID, owner, deadline, state, completion evidence | Configured task system |
| AgentPrincipal | authenticated ID, granted scopes, issuer, expiration | Deployment authority |
| ActionProposal | exact payload, evidence, reason, version, validity | CRM |
| PolicyDecision / Approval | allow/deny/review, authority, payload hash, scope, expiry | Policy authority |
| Job / Execution | ID, idempotency key, lease, attempts, state, receipt | Operational store |
| Playbook | version, trigger, tools, budgets and stop conditions | Authorized configuration |

Store money in exact minor units/decimal with explicit currency. Commercial
probability and model confidence are separate optional values. Unknown is not zero.
IDs are opaque and namespaced. Without stable source IDs, renames need reconciliation.
Fusions preserve provenance and redirect references after identity review.

Action lifecycle: proposed → policy_evaluated → authorized or awaiting_approval or
denied → queued → running → succeeded/failed/unknown. Expiration, revocation and
cancellation are explicit. Lease expiration does not prove that no effect occurred.

### 7.6 Agent and provider contracts

Agent tools expose input/output schemas, side effects, authority, limits and retry
semantics. Business errors include a stable code, retryability and recovery guidance.
Protocol/schema errors remain distinguishable. Responses provide bounded records,
source IDs and versions instead of dumping the entire brain into model context.
Pagination consistency and truncation are documented, not hidden.

Provider contract: describe capabilities; search/read; resolve identity candidates;
optional listChanges; optional propose/apply write with expected revision; health
and coverage. A generic MCP connection still requires semantic mapping to this
contract; MCP transport alone does not make an arbitrary brain compatible.

Mappings declare locations, types, fields, IDs, aliases, namespaces and writable
fields. Preserve unknown metadata. Isolate malformed documents with diagnostics.
Unsupported, denied, conflict, unavailable, stale and not_found are distinct.
Missing information is not proof of global absence. Native and external providers
must pass the same synthetic contract tests.

### 7.7 Native memory and storage

Native knowledge layout: people/, organizations/, meetings/, notes/, playbooks/,
briefings/ and a versioned manifest. Markdown has explicit IDs and provenance.
SQLite owns operational state, jobs, policies and receipts. Search indexes are
reconstructible; execution state is not disposable.

Git is optional versioning/sync for knowledge. It is not a task queue, distributed
lock or immutable audit guarantee. Knowledge edits must not overwrite transactional
commercial fields. Backup includes consistent knowledge and database snapshots.
Deletion policies account for replicas and Git history without promising remote erasure.

### 7.8 Architecture

```text
AI agents / GrokBot / orchestrators
                 |
      MCP + structured CLI + API
                 |
       CRM domain + policy evaluator
         /           |            \
 Brain adapters   Durable store   Scheduler/executor
      |           + audit log          |
 External/native    SQLite       Authorized channels

Optional console observes the same state and contracts.
```

Go core with embedded optional console; SQLite local transactions; FTS before
optional vectors; no mandatory Redis or external DB. One scheduler authority per
workspace. MCP stdio is the first agent transport. Authenticated remote transport
is a separate deliverable. Local HTTP binds to loopback and trusts the OS owner.

The reasoning model belongs to the agent runtime. The CRM does not require a
particular LLM or execute untrusted playbooks as unrestricted system instructions.
Git conflicts stop sync and surface reconciliation work.

### 7.9 Autonomy, authorization and reliability

Autonomy is bounded by explicit policy, not by the presence or absence of a human
UI. Policies can authorize routine local or external operations within scope.
Higher-impact or ambiguous operations may require approval. Default-deny applies
to capabilities that are unavailable or lack authority. Agents cannot self-grant
permissions through notes, prompts or their own policy edits.

Authorization binds principal, workspace, recipients, channel/account, exact
payload/attachments, limits and validity. Revalidate before execution; changes or
revocation invalidate the grant. Existing user/source restrictions remain effective.

Write state and outgoing work atomically. Workers acquire leases and record
receipts. Use provider idempotency keys when supported. If a timeout may follow a
successful send and deduplication cannot be established, mark unknown and reconcile;
do not claim universal exactly-once execution or resend blindly.

Keep secrets out of knowledge and Git. Scope retrieval before ranking, minimize
logs, redact credentials and test prompt injection. Per-agent identities require
actual authentication; a model-supplied actor string is not proof of identity.

### 7.10 Nonfunctional targets

Proposed benchmark: Linux x86_64/arm64, 2 vCPU, 2 GB RAM, SSD, remote LLM; corpus
10,000 notes / 100 MB text. Publish machine, workload and exclusions with results.

- Core idle RSS ≤150 MB; indexing peak ≤512 MB.
- Warm textual search p95 ≤500 ms; local indexed reads p95 ≤300 ms, excluding LLM/network.
- Initial indexing ≤5 min; due work detected within 60 s when healthy.
- Explicit date/timezone, exact currency, versioned schemas and Unicode text.
- No external telemetry by default. Persistent budget accounting across restarts.
- Restore exercised before release; RPO/RTO depend on deployment and backup policy.
- English product contracts; preserve source language and Unicode entity names.

Current full-scan alpha has not established these performance targets.

### 7.11 Release validation

Mandatory suites: headless native/external/alternative-schema journeys; MCP
initialization/discovery/calls; malformed input; bounded pagination; ambiguous
identity; source revocation; source-only writes denied; version conflicts; replay
and crash recovery; stale snapshots not reopening tasks; policy allow/deny/review;
changed/revoked payload approval; ambiguous send reconciliation; prompt injection;
budget exhaustion; scope isolation; backup/restore and migration compatibility.

A real runtime smoke test must be reported separately from fixtures. Never test
external sending on real recipients without applicable authorization. Optional
console checks cover English text, keyboard/focus and responsive/error states;
these checks are secondary to the agent contract.

### 7.12 Open-source delivery

Apache-2.0. Public code, schemas, synthetic fixtures, adapter examples and docs;
private source material stays outside the repo. Audit dependency licenses before
copying third-party implementations. Include README, agent contract, GrokBot setup,
provider guide, CONTRIBUTING, SECURITY, CHANGELOG and migration/backup guidance.

One command runs nonempty verification batches and emits an aggregate report with
useful exit codes. Reuse the verification skill/script for recurring work. Publish
versioned binaries/checksums only after checks; upgrades back up state and reject
incompatible versions instead of silently migrating.

### 7.13 Open decisions and risks

Alpha decision: owner-controlled local token mappings and tool scopes for principals.
Open: first outbound channel and its idempotency support; approval grants and policy
distribution beyond local configuration; live GrokBot transport/environment; initial
playbook set; benchmark calibration; eventual shared-workspace deployment model.
No hosted offering or monetization is assumed.

Risks: integration breadth, duplicated authority, stale source context, extraction
errors, unsafe agent delegation, retry duplication, write conflicts and model cost.
Mitigate with small tested adapters, explicit ownership, bounded provenance-aware
retrieval, structured exceptions, authenticated scopes, receipts, preconditions
and durable budgets. No compatibility or economic claim substitutes for evidence.

## 8. Delivery plan

**Phase 0 — Contracts.** Validate provider, tool, policy and runtime requirements;
prepare synthetic fixtures and the execution-channel spike.

**Phase 1 — Agent-native alpha.** Native/read-only brain providers; opportunities;
structured MCP/CLI/API; capability discovery; bounded retrieval; local drafts;
headless tests. Console remains optional. This is the current implementation stage.

**Phase 2 — Operational MVP.** Idempotent commands, task authority integration,
scheduler, policy evaluation, one executor, receipts, recovery and restore. Gate:
all P0 workflows work without browser interaction and failure suites pass.

**Phase 3 — Four-week pilot.** Authorized deployments, measured agent task success,
policy correctness, recovery and operating cost. Critical integrity defects block release.

**Phase 4 — Public release and expansion.** Reproducible installation, documented
compatibility, binaries, security process; further adapters and authenticated
multi-agent coordination based on demand.

No committed schedule or team estimate. Excluded from the first MVP: campaign
blasting, dialer, ERP/billing, unrestricted autonomous outreach, hosted multi-tenancy,
a visual workflow designer, marketplace and compatibility with unsupported providers.

## Public references

- https://github.com/modelcontextprotocol/go-sdk — SDK used for MCP transport.
- https://modelcontextprotocol.io/specification/2025-11-25/basic/transports
- https://www.sqlite.org/whentouse.html

Private case-study links and deployment details are intentionally absent. Product
requirements are not evidence of current implementation; consult STATUS.md.
