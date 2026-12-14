# Changelog

## Unreleased

- Report accuracy. `crm_sources op=record` accepts `direction` (`outbound` or
  `inbound`); `crm_reports kind=owner` adds `sent_external` (outbound
  email/message sources in the window, separate from the CRM action ledger in
  `sent`; present only when the caller has `sources:read`) and `won_total` /
  `lost_total` next to the window counts, with labelled text. Opportunities whose
  custom text field `import_batch` is non-empty are a historical load: owner and
  summary reports show them apart (`historical_import`) and keep them out of the
  active-funnel numbers; unmarked workspaces see no change. `stage_counts` keeps
  its default-pipeline meaning, now declared by `stage_counts_scope`, with the
  additive `stage_counts_all_pipelines` for custom pipelines. Define
  `import_batch` as a text field in `config.json` `schema.fields` to use the
  marker. A source already recorded keeps its first direction. Other reports
  (panel, commercial, scoreboard) do not yet separate historical loads.

## v0.30.0 — 2026-12-12

[Release notes](docs/releases/v0.30.0.md) cover indexed recommendations,
weekly census reconciliation, Hermes registry verification and local model
evaluation. Allow for index construction at first open.

## v0.29.0 — 2026-12-12

[Release notes](docs/releases/v0.29.0.md) cover internal stall reviews,
signed email evidence, frozen conversion forecasts and disposable client checks.
Schema 22 is unchanged. Live deployment and pilot acceptance remain separate.

## v0.28.0 — 2026-12-12

[Release notes](docs/releases/v0.28.0.md) cover objective dispatch protection,
relationship evidence, cohort reconciliation, strategy review and encrypted
recovery checks. Schema 22 is unchanged. Live host acceptance remains separate.

## v0.27.0 — 2026-12-12

- [Schema 22](docs/releases/v0.27.0.md) adds scoped decision costs, policy versions
  and append-only corrections. Reports separate delivery evidence by provenance.
- Add JSON entities, SQLite projection, four-layout tests, objective leases
  and offline strategy and pilot review.

## v0.26.0 — 2026-12-12

- [Commercial guidance](docs/releases/v0.26.0.md) adds next-action review,
  buying links, contribution scenarios and versioned sales decisions.

## v0.25.1 — 2026-12-08

- Keep Git/source-only documentation linters in source verification; run their
  regression tests and all real-binary journeys in package verification without
  requiring repository metadata or Go source files in release archives.
- Includes the sales-loop additions below. v0.25.0 publication was blocked by
  its package verification gate; no public v0.25.0 release was published.

## v0.25.0 — 2026-12-08 — source tag only

- First-class call records over call/meeting sources: participants, outcome,
  summary and owner; one record per source with optimistic versioning; joined
  context (call + commitments + review) via `crm_sources` op=calls/call_id and
  included in `crm_get_context`.
- Versioned playbooks in SQLite (`crm_learning` op=playbook,
  activate_playbook, playbooks): draft versions per slug with ordered steps
  and validated evidence refs; explicit activation archives the previous
  active version.
- Proposal documents (`crm_revenue` op=proposal, decide_proposal,
  proposal_status, proposals): deterministic Markdown rendered from approved
  or sent quotes plus agent narrative sections, payload-bound approval and
  receipt-backed status lifecycle.
- Labeled synthetic transcript eval fixtures in `examples/evals/` for
  agent-runtime contract replay.
- Coaching feedback loop: reviews record whether the rep applied the coaching
  (`followed`/`followed_note`, updatable by re-saving) and the weekly report
  cross-tabs follow-through with deal outcomes.
- Win-score calibration (`crm_learning` op=calibration): backtests every
  closed deal rescored N days before close using only prior data, with Brier
  score and reliability buckets — an honest out-of-sample check versus the
  in-sample figure.
- Connector/transcript ingestion guide (`docs/CONNECTORS.md`).
- Robustness tests: concurrent conflicting deal updates and contended
  idempotency keys across connections, corrupted-payload fault injection.
- Database schema v20 (calls, playbooks, proposals tables).
- Add verification checks that fail when current agent-facing Markdown names an
  unregistered MCP tool or a Git-tracked text file contains an absolute personal
  home path; correct stale tool names in current docs and skills.

## v0.24.1 — 2026-12-08

- Fix published-release console verification to use the checked-out/package scripts
  with the installed binary; the binary-only installer does not copy scripts.
  CRM runtime behavior is unchanged from v0.24.0.

## v0.24.0 — 2026-12-08

- Add explicit transactional opportunity patches with version checks, omitted-field
  preservation, deliberate clearing, exact monetary integers and scoped replay.
- Make CLI help/version work without a workspace; restore executable installer mode.
- Repair owner console projections and bounded pagination, linked opportunity names,
  loading/error recovery and duplicate report code; add rendered Chromium E2E to CI.
- Filter MCP discovery by relevant scopes and enabled modules, including remote
  clients; remove repetitive output schemas without changing result envelopes.
  Add reproducible role-specific schema byte measurements.

## v0.23.0 — 2026-12-07

- Keep a previously stored opportunity amount when an update omits `amount_minor`. Sending `amount_minor` (including 0) still replaces it.
- Add record-only `record_historical` and revision-checked `reconcile_historical`,
  with unique source references, current-scope replay guards, preserved evidence
  history, privacy erasure and no dispatch token or send authority.
- Distinguish omitted/explicit-zero amounts in command identity and imports; reject
  null, duplicate and noncanonical financial fields.
- Enforce CRP-17 and CRP-7 in the action lifecycle: an `unknown` outcome now
  blocks planning or dispatching a replacement to the same recipient and
  channel (equivalent body, or the same linked commitment) with
  `outcome_unknown` until reconciled, and autonomous/`auto_approve` actions
  record a `basis: "rule"` approval naming the configured rule and the exact
  payload hash (owner decisions record `basis: "owner"`/`"external"`).
  `always_ask` channels still wait for the owner.
- Fix the installer on restricted root environments: extract the release
  archive with `tar --no-same-owner` instead of restoring archived ownership.
- Replace duplicated CRP prose with a mechanical record checker:
  `scripts/crp_check.py` validates protocol cycle records (exact quote,
  payload-hash-bound unexpired approval, no self-approval, replay never
  re-authorizes, `unknown` blocks replacement dispatch and never closes as
  kept, unknown metrics are null not zero, missed runs are never healthy),
  `scripts/test_crp_check.py` proves each broken rule fails, and
  `scripts/verify.py` runs it. The six unbreakable rules now have one
  canonical text (AGENTS.md); AGENT-OPERATIONS maps each rule to its
  enforcement instead of repeating it, FOLLOW-THROUGH points to
  APPROVAL-MODES for mode definitions, and the protocol examples point to
  the checker instead of restating the checks in prose.
- Add a private integration-verification batch with source snapshots, SQLite backup,
  idempotent import replay and shadow reconciliation; explicit apply only.
- Add a configurable read-only SQLite-to-JSON canonical task bridge, synthetic
  CLI/HTTP/MCP acceptance and a reusable integration skill. No external-note writes,
  implicit native task fallback, host scheduling or live production claims.

## v0.22.0 — 2026-12-07

- Add a text-ablation eval (`scripts/text_ablation_eval.py`,
  `examples/text-ablation/`, `docs/TEXT-ABLATION-EVAL.md`): the same 22
  fictional tasks run under full agent-facing prose, compressed minimal
  rules and no context, measuring success, adapter-reported tokens (unknown
  when unreported, never zero) and wall time per condition and per rule.
  Keep/delete/encode recommendations require operator-adapter evidence with
  at least 5 repeats and no unknown/missing attempts; synthetic fixtures
  validate the harness only and no real agent has been run yet.

- Add opt-in read-only routine deadline monitoring to the existing host
  coordinator; missed runs produce stable alert IDs without sending or scheduling.
- Reject missing workspace/brain roots before creating runtime storage, preserve
  recovery discovery in running services, and prevent native writers rebuilding
  missing roots. Add synthetic runtime/metadata/monitoring regression journeys.

- Publish the Commitment & Receipt Protocol as an open draft specification
  (docs/PROTOCOL.md, 1.0.0-draft; name proposed, pending owner decision),
  separate from the product: numbered MUST/SHOULD requirements for exact-quote
  commitments, payload-hash-bound approval, rule-bound autonomy, single
  idempotent dispatch and delivered/failed/unknown receipts, with fictional
  worked examples in examples/protocol/. The absence alert remains a host
  contract, not a product mechanism.

- Add evidence-bearing follow-up closure, scoped identity triage with SLA and
  a combined operational panel. Current visibility applies before summaries,
  deduplication, mutation and cached replay; unavailable task counts are omitted.
- Migrate schema 18 to 19 for triage. Rollback to an older binary requires the
  matching pre-upgrade database/configuration backup.
- Add a protocol-conformance benchmark (`scripts/protocol_benchmark.py`,
  `examples/protocol-benchmark/`, `docs/PROTOCOL-BENCHMARK.md`): 16 fictional
  scenarios for the Commitment & Receipt Protocol in `docs/PROTOCOL.md`,
  including negative cases for paraphrased quotes, payload changes after
  approval, self-approval, dispatch replay, resends after `unknown` receipts,
  sends outside the approval mode, invented numbers and fabricated zeros.
  The harness runs only an operator-supplied adapter command (never commands
  from fixtures), reports pass/fail/unknown/missing over the full denominator
  without declaring a winner, and ships synthetic conforming/nonconforming
  fixtures. Synthetic results are harness self-tests, not evidence about any
  real agent or runtime; no real adapter has been benchmarked yet.

- Refresh PRODUCT.md download links to the latest release and pin its install
  example to v0.21.1.
- Document the generic core versus private instance configuration, the six
  unbreakable operating rules for agents, and an adoption path for any
  relationship-based business (AGENTS.md, docs/AGENT-OPERATIONS.md,
  docs/ADOPTION.md). Examples are fictional; no deployment-specific data,
  names or schedules are included.

- Add private weekly operational pilot reports from pinned commitment captures:
  explicit census, due-date denominators, exclusions, unresolved/cancelled outcomes,
  policy reviews, incidents, interventions, latency and currency-separated costs.
- Add real-binary pilot reporting E2E, strict artifact/time validation and reusable
  verification guidance; no claims of elapsed live pilot or provider confirmation.

- Add the portable contract v1 (docs/PORTABLE-CONTRACT.md, roadmap R6): an
  open, versioned export/import bundle with a manifest (per-section counts
  and SHA-256, explicit missing sections with null counts, declared
  credential redactions), a JSON Schema, fictional examples, and a
  standalone standard-library tool (`scripts/portable_contract.py`) that
  validates bundles and converts between today's `agentic-crm/v2` record
  export and the bundle, with round-trip tests
  (`scripts/test_portable_contract.py`). Conversion from the current export
  is partial by construction — triage, memory notes, events, read audit and
  the command ledger are declared missing until the product emits them
  natively; no Go behavior changes in this increment.

## v0.21.1 — runtime version and evaluation records

- Fix local and remote MCP server version reporting; release builds inject the exact tag and packaged/public-install E2E enforce it. Development builds report their build provenance.
- Add an offline scorer for repeated, pinned host trial records with state/policy checks, missing/unknown outcomes, reported usage/costs and review samples. Synthetic tests do not establish live model quality.


## v0.21.0 — relationship and commercial intelligence

- Add owner-configured catalog recommendations with repeat intents, source-backed paid history and explicit fit/availability blocks.
- Add owner-approved native profile fields with existing revision, projection and write-authority checks.

- Add source-backed relationship observations, explicit channel preferences,
  conflicts, expiry, immutable corrections and retractions with privacy/erasure (schema 18).
- Preserve immutable relationship/commercial provenance across explicit entity
  merges and enforce opportunity-linked identity projections on source reads.

- Add immutable source-backed commercial facts, transaction/catalog snapshots,
  purchaser/beneficiary context, corrections and bounded refunds/cancellations
  through CLI/MCP/HTTP, with historical-contact replay checks and subject erasure (schema 17).

- Add frozen LTV quality monitoring on later cohorts, drift/staleness/support alerts,
  retrospective provenance and financial visibility guards.
- Add a pinned GitHub/local Git financial evidence adapter with private readiness
  reports, explicit declarations, authenticated imports and idempotent retries.

- Add versioned financial evidence imports, automatic CAC control/census reconciliation and temporal holdout-calibrated contribution LTV with explicit abstention (schema 16).

- Add immutable unit-economics snapshots: declared complete allocated acquisition costs and customer census, finite-horizon contribution LTV scenarios, policy-checked replay/read and explicit corrections (schema 15).

- Add scoped commercial analytics for customer revenue, repeat customers,
  opportunity/stage conversion, recorded ad costs and explainable review suggestions.
- Distinguish partial-cost acquisition ratios and observed customer value from
  unavailable complete CAC and predictive LTV; preserve currency and access boundaries.

- Add generic catalog metadata and scoped catalog/customer product history reads,
  preserving quote-version prices and distinguishing opportunity state from delivery.
- Add an evidence-linked relationship summary with permission-filtered channel
  counts, source revisions, time windows and explicit unknown preferences.
- Expose recommendation sample counts and heuristic score basis with null purchase
  probabilities; isolate offer cohorts and coordination blocks by visibility.
- Extend the existing CLI/MCP/HTTP E2E journey for these foundations.

- Add owner-only mapped-folder coverage diagnostics and on-demand caller-scoped agent coverage. Preserve hidden data boundaries and keep session discovery free of coverage scans; migration verification remains unknown until owner source reconciliation.

- Default opportunity lists to compact summaries, retaining explicit full-record reads and priority recommendations.
- Document one-command Claude Code/Codex registration and Claude Desktop setup with client validation limits.

- Recommend one token-efficient weekly GitHub release check per deployment, with cached results, deduplicated notices and policy-bound verified upgrades.

- Require intake before idle, role-specific outcomes and explicit live-host activation evidence. Add an incremental ingestion skill and a bounded POSIX host coordinator with leases, dependency ordering, checkpoint evidence and retry backoff; templates remain disabled until configured.

- Redraw the README "How it works" diagram as light and dark SVGs that read well in both GitHub themes, with a numbered walk-through.
- Add a comparison with Salesforce, HubSpot and Zoho CRM to the README and docs/COMPARISON.md.
- Add a portable Hermes Agent plugin (scoped MCP server and operating skill), identity-checked installer, real-binary adapter E2E coverage and a four-runtime MCP registration plan.
- Add per-agent brain exclusions by folder, entity ID, and frontmatter value.
- Add optional fail-closed read auditing and expose audit write failures in readiness.
- Derive stable external note identities from configured frontmatter fields without writing to the source; isolate duplicate identities and report identity sources in doctor.

## v0.20.0 — usage observability

- Add private hourly usage aggregates for actual tool calls and direct worker cycles,
  including final response failures and mean/max server processing latency.
- Add on-demand caller-only adoption evidence and audit-scoped workspace reports
  with report-local agent aliases, retention, explicit coverage limits and truncation.
- Add a private one-command exporter and real CLI/HTTP/MCP/worker regression tests.



## 0.18.0-alpha — 2026-12-04

- Document token-efficient communication in the GitHub overview, GrokBot onboarding and transport examples, with a reproducible byte-size benchmark and migration guidance.

- Default status to compact session discovery; preserve full discovery with `section=all`.
- Enforce 16 KiB read response budgets with `output.fields` and explicit byte overrides; keep write receipts complete. Compact machine JSON and document the task-driven stop/wake protocol.
- Add a GitHub-native product page and versioned release notes.
- Update local and isolated MCP server metadata to 0.18.0-alpha.
- Compatibility: full status discovery now requires `section=all`; reads over 16 KiB need narrower fields or an explicit byte budget. Mutation receipts remain complete.

## 0.1.0-alpha — 2026-12-03

- Native Markdown brain and configurable read-only external adapter.
- SQLite opportunities with optimistic concurrency, next actions and local drafts.
- Loopback API/CLI and responsive Portuguese UI.
- Synthetic fixtures, verification script/skill, CI and sanitized PRD.
- No external sender, scheduler, MCP server or remote authentication yet.

## 0.2.0-alpha — 2026-12-03

- Reoriented the product around AI agents as primary clients; the console is optional.
- English product text, fixtures, documentation and revised agent-first PRD.
- Native stdio MCP server using the official Go SDK, JSON tool CLI and HTTP routes.
- Shared capability discovery, paginated retrieval, bounded entity context and structured errors.
- Browser-free agent journey and MCP discovery/call tests.
- Execution remains unavailable; future authorization is policy-driven, not mandatory human interaction for every operation.

## 0.3.0-alpha

- Atomic, actor-scoped retry keys for opportunity/draft commands.
- Token-authenticated tool scopes with deny-by-default and blocked approval requirements.
- Successful SQLite mutation events with actor, key, request hash and record ID.
- Policy mode blocks legacy HTTP routes and auto-loads workspace policy.json.
- Replay/restart/concurrency/rollback and transport authorization verification.

## 0.4.0-alpha

- Canonical native tasks with version checks; explicit read-only JSON task bridge.
- Durable agent-pull draft jobs: due dates, leases, fencing, retry budgets/backoff,
  cancellation, task revalidation and atomic draft receipts.
- Reject stale/regressed snapshots; connected brains have no implicit task fallback.
- Transactional SQLite v3 migration, task/job scopes and real-process E2E coverage.

## 0.5.0-alpha

- GrokBot bootstrap: private credentials, generated MCP configuration, worker startup and readiness.
- Evidence-backed briefs and assessments with model/actor attribution and exact source validation.
- Workspace-wide persistent reasoning reservations, job attempts and signal budgets.
- Pipeline analytics, transparent next-action ranking and four proactive playbooks.
- Durable signal queue, acknowledgments, condition resolution and background worker.
- Real-process bootstrap/worker/intelligence/MCP E2E coverage; transactional schema v4.

## 0.6.0-alpha

- Follow-through: `record_source`, `save_commitments`, `resolve_commitment`, `plan_action`,
  `grant_approval`, `begin_dispatch`, `record_outcome`; tools `crm_list_sources`,
  `crm_get_source`, `crm_list_commitments`, `crm_list_actions`, `crm_fulfillment`.
- Exact-quote evidence for commitments against agent-recorded sources; cross-agent dedupe.
- Payload-bound approvals with expiry, no self-approval, configurable auto-approve channels.
- Single dispatch with tokens; unknown outcomes block resending until reconciled.
- Delivered receipts fulfil linked commitments; on-time rate and attention list.
- Multi-agent: role presets, `crm_roles`, `crm_whoami`, opportunity `owner`, handoff and
  `opportunities:manage`; bootstrap `--agents id:role,...` issues per-agent tokens and MCP configs.
- Schema v5. The CRM still sends nothing and contains no connectors.
- Company-agnostic playbook authoring: `skills/playbook-author` method and
  `playbooks/_template` (PLAYBOOK, GUARDRAILS, VOICE) for any company and any agent.

## 0.7.0-alpha

- Owner-configured pipelines and stages with open/won/lost categories; default pipeline kept.
- Typed custom fields (text, number, date, enum, boolean, money), required and per-pipeline.
- Account pipelines for post-sale; `date_field_alert` playbook for any date field.
- `crm_wait_events` long-poll with filters and cursor; loopback webhooks from the worker.
- `crm_timeline` and `crm_pipeline_history` from recorded stage transitions.
- `crm_schema`; `events:read` scope in every role; schema v6.

## 0.8.0-alpha

- Agents carry person, team and visibility (own, team, all) with role defaults.
- Opportunities and attached commitments, actions, signals, insights, drafts, briefs,
  analytics and timelines are filtered by visibility; hidden IDs return not_found.
- Sources can be private, team or shared.
- Owner changes recorded and shown as handoffs in the timeline.
- `crm_scoreboard` per agent, person or team; `crm_directory`; bootstrap `id:role:person:team[:visibility]`.
- Schema v7.

## 0.9.0-alpha

- `crm backup-keygen`, `crm backup`, `crm verify-backup`, `crm restore` (owner commands).
- Consistent snapshots sealed with age to owner public keys; manifests with SHA-256.
- Daily/weekly/monthly rotation and worker scheduling via `backup.interval_hours`.
- `crm_backup_status`, `crm_run_backup`, `record_backup_upload` with size/hash checks.
- `skills/backup-operator`: shipping backups to Dropbox, OneDrive or Google Drive.
- Schema v8.

## 0.10.0-alpha

- Consolidated MCP surface into 16 typed tools and 3 MCP resources (`crm://status`, `crm://schema`, `crm://playbooks`).
- Unified `Drafts` and `Jobs` into `Actions` (`scheduled_for`, canonical `task` revalidation, worker leases, retries and visibility-checked cancellation); removed dead `events`, `drafts` and `jobs` tables (schema v9).
- Direct human-in-the-loop approval inside GrokBot (`crm_actions` `op=approve` with confirmation `note` and `payload_hash`; `auto_approve: ["*"]` and optional `require_separate_approver`).
- Event-driven GrokBot wake-ups from `crm work` (`wake.url`, `cooldown_seconds`, fingerprint deduplication) replacing 60-second idle LLM polling.
- Enriched `crm_get_context` with `contact_ids[]`, linked meeting/message `sources` (stored with separate `body` column), `open_commitments`, `recent_actions` and `timeline`.
- Idempotent native entity/playbook creation and revision-checked updates (`crm_save_entity`); `(mtime, size)` brain scan cache; 1-step `crm_insights` with optional token/cost metrics and unused reservation refunds.
- Expanded channels (`x`, `telegram`, `slack`, `discord`) and embedded `crm setup` + `--token-file` in the Go binary.

## 0.11.0-alpha

- `access` config: blocked, confidential and hidden levels; `brain:read_confidential` scope.
- Per-agent brain projections (`allow_folders`, `deny_tags`, `fields`) at every brain read.
- Read audit (`read_audit` table, `crm_reports kind=access_audit`) without content.
- Events filtered by record visibility (actions, commitments, sources, insights, signals, entities).
- `crm subject-export` and `crm subject-erase` (LGPD/GDPR).
- Isolated mode: `crm mcp --remote` / `crm call --remote` with `--token-file`.
- Scope × tool matrix test. Schema v10.

## 0.12.0-alpha

- `crm import-suggest`, `crm import` (dry run / `--apply`, idempotent by `external_ref`) and `crm shadow-report`.
- `crm assign-ids` for stable identities; quoted `type` accepted.
- External approval authorities with `authority` and `authority_ref` on approvals.
- Optional `modules`; `crm_search fields`; `doctor` identity/policy health in policy mode.
- Coexistence shim example; release workflow publishing binaries and checksums.

## 0.13.0-alpha

- Contact rules enforced at plan and dispatch; opt-outs and human takeovers.
- `crm_contacts` (rules, check_list, optout, takeover) and `crm_learning` (messages,
  record_response, experiments, icp, fit, review, benchmark, coach, weekly).
- Message tags on actions; `learning` config; protected attributes refused for ICP.
- `skills/outbound-operator`. Schema v11; 18 tools.

## 0.14.0-alpha

- One-page README; STATUS shows only the current state with measured performance.
- `crm reference` generates docs/REFERENCE.md from the registered tools; a test fails on drift.
- Runtime-neutral adapters guide (GrokBot, Claude Code, Codex, isolated mode).
- `language: pt-BR` translates agent recovery guidance; codes stay in English.
- Tests for `cmd/crm`; opt-in volume test (100k notes, 50k opportunities).
- Brain cache no longer resets above 25k notes (cached scans 6x faster on large brains).

## 0.15.0-alpha

- `crm_learning op=win_score`: chance of winning per open deal from stage conversion and
  signals that separated wins from losses, with likelihood ratios and Brier score.
- Product catalog (`products`), `Deal.products`, `op=offers` next best offer from co-purchase
  rules with timing, detractor and open-deal blocks, promoter boost.
- NPS: `record_nps` (detractors hand open deals to a human), `nps` report with margins,
  `nps_due` survey list (`nps` config). Schema v12.

## 0.16.0-alpha

- Line items on opportunities (quantity, catalog price, discount, totals, MRR);
  `close_date`, `forecast_category`, close-date push history.
- `crm_revenue`: weighted forecast with commit/best case, quotas, attainment, coverage
  and risks; weekly snapshots and forecast accuracy; versioned quotes with discount
  approval bound to the version and acceptance receipts.
- `crm_marketing`: lead capture with consent and attribution, touches from analytics and
  ad platforms with identity stitching, channel classification, first/last/linear
  attribution with ad spend and ROAS, engagement/MQL scoring, segments and journeys.
- Subject export and erase cover marketing data. Schema v13; 20 tools.
- `skills/marketing-revenue-operator`, docs/REVENUE-AND-MARKETING.md.

### PR11 review hardening

- Checked exact revenue arithmetic and visibility-safe forecasts, quotas and historical aggregates.
- Transactional quote/marketing authorization, evidence scope checks and replay checks after handoffs.
- Hash click identities, sanitize relative URLs and reject conflicting analytics bindings.
- Include resolved entity identifiers and analytics identities in subject export/erase.
- Recheck consent, suppression and action association for journeys; filter segment evidence.
- Add real-binary revenue/marketing regression journeys across CLI, MCP and HTTP.

## 0.17.0-alpha

- Approval modes in `execution.mode`: `approval` (default) or `autonomous`, with
  `auto_approve` and `always_ask` channel exceptions, like a coding agent's permission
  modes. Invalid modes and channels are rejected at load.
- In approval mode with a policy, only the owner's `approver` credential can approve;
  agents (including `crm_manager`) get `forbidden`. Chat-relayed approval with a note is
  now an explicit opt-in (`allow_chat_approval`).
- `crm setup --mode approval|autonomous --language en|pt-BR` and an owner approval key
  (`tokens/owner.token`) with no MCP config.
- Owner console rebuilt on the scoped tools API: approvals with the exact text,
  pipeline and message history; works in policy mode with the owner key; English or
  Portuguese from `config.json` `language`.
- `scripts/install.sh`: checksum-verified install of released binaries, then setup.
- Modules `learning`, `revenue` and `marketing` are off by default (17 tools on a fresh
  workspace); turn them on in `config.json` `modules`.
- Docs: approval modes guide; stale tool names from early alphas replaced with the
  current contract; README, GrokBot guide and install prompt use the installer.
- Accounts: `crm_contacts` `op=duplicates` (likely/possible groups), `op=merge`
  (explicit, audited, `opportunities:manage`; repoints opportunities, sources, NPS,
  touches and enrollments; merged IDs resolve to the survivor) and `op=merges`.
  Organizations take `parent_id`; entity context rolls up branches. Database schema 14
  (backups from schema 13 must be restored with the 0.16 binary).
- Owner report: `crm_reports kind=owner` (approvals waiting, sent outcomes, late and
  kept promises, open pipeline, won/lost, next steps due) as data plus ready-to-send
  text in `config.json` language; shown in the owner console's Report view and
  readable with the owner key.
- One HTTP data path: the legacy `/api/deals`, `/api/brain`, `/api/entities`,
  `/api/actions`, `/api/schema` and `/api/export` routes were removed; the console and
  every client use `POST /api/tools/NAME` (`crm export` remains for JSON export).

## 0.19.0-alpha — 2026-12-04 — complete agent profile and delivery roadmap

- Add runtime-independent `setup --profile agent-full` for GrokBot, Claude, Codex,
  Hermes and other MCP clients, preserving approval and canonical task authority.
- Add strict local profile readiness for modules, nonempty brain, stable identities
  and fresh external tasks, separately from runtime/connector acceptance.
- Fix missing contact, learning, marketing and revenue scopes in default operational
  agent provisioning; confidential brain access remains an explicit separate grant.
- Add a private-config template, phased outcome-based roadmap and real CLI/MCP/HTTP
  profile regression suite. Core module defaults and existing workspaces remain unchanged.

- Publish five platform binaries with adapter guides, skills and templates; gate release
  publication on full source verification and packaged Linux E2E.
- Add `scripts/verify_release.py --version v0.19.0` for checksum-verified public
  installation and the existing binary-only E2E suite, without invoking Go.
- Serialize backup inspection and retention across processes to prevent concurrent
  rotation from removing an archive during verification; cover eight concurrent backups.
