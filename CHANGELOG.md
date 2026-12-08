# Changelog

## 0.17.0-alpha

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
- Database schema v14 (calls, playbooks, proposals tables).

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
