---
name: verify-crm
description: Verify changes to Agentic CRM across native and external Markdown modes using isolated fixtures.
---
# Verify Agentic CRM

Run `python3 scripts/verify.py --output artifacts/verify.json` from the repository.
Read every failed check, fix the cause, and rerun affected checks. Never use a real
brain as a mutation fixture. An empty doctor scan must fail rather than count as
integration success. Review UI changes in the rendered app at desktop and mobile
sizes with keyboard navigation; automated tests do not replace visual judgment.
Report actual results and explicitly separate fixture compatibility from live
Grok runtime validation. Never claim an outbound action occurred: alpha has no sender.

Agent-first regressions must include headless tool flows and real MCP client/server
calls. Assert structured outputs, bounded reads and explicit capability limits.
Review English product copy separately from source content, which is not translated.

Command/policy changes must retain restart replay, conflicting key, concurrent
connections, rollback, token denial, approval-required and legacy bypass coverage.
The smoke journey must exercise scoped CLI and actual MCP commands using synthetic
credentials only. Never describe successful SQLite audit as a complete audit trail.

Every behavior increment must include an actual end-to-end agent journey. For
scheduler changes, run the HTTP/CLI suite in both native and external task modes
and the real stdio MCP journey. Preserve hard-restart lease recovery, worker races,
stale-token rejection, task completion, snapshot regression, scope revocation and
one-draft checks. Record the nonempty aggregate report.

Deployment/intelligence changes must exercise bootstrap and its generated MCP config,
a genuinely running worker, automatic signal/draft creation, citation rejection,
usage reservations, authorization and restart persistence. Synthetic assessments
validate the contract; never report them as a live GrokBot model evaluation.

Follow-through changes must preserve handoff replay after ownership changes,
current-scope checks before replay, grant expiry before first/retry dispatch,
auto-approval revocation, and reconciliation-only dispatch replay. Exercise the
manager job lifecycle and validate token-file IDs before creating workspace state.

Schema/realtime changes must run scripts/e2e_schema.py through the batch verifier:
actual CLI and MCP discovery/writes, HTTP scope denial, running worker delivery,
redirect rejection, cursor persistence and restart. Preserve cross-store ordering,
strict typed fields, zero-day alerts and windowed history regressions.

People/team changes must run scripts/e2e_visibility.py through the batch verifier.
Cover same-person and team access, cross-team denial, private source visibility,
transactional command guards, handoff replay with current scopes, scoreboard scope
denial, filtered history and corrupt-storage fail-closed behavior through real
CLI/MCP/HTTP transports. Keep production sources read-only.

Backup changes must run scripts/e2e_backups.py through the batch verifier. Cover
bootstrap's generated default token and MCP configuration, CLI/MCP/HTTP backup,
status and upload receipts, restore roundtrip, wrong keys, tampering and absent
manifests. Preserve unique concurrent publications, safe manifest rotation paths,
worker backup scope denial/approval, denied-cycle isolation and nonzero backup
failure exits. Use disposable synthetic workspaces and keep owner keys private.

Privacy changes must run scripts/e2e_privacy.py through the batch verifier. Cover
projected fields and hidden events for all-opportunity callers, per-record audit,
owner export/confirmed erase of blocked archived notes, and remote CLI/MCP over
authenticated HTTP. Keep OS isolation and live data-erasure claims separate.

Complete-profile changes must run `scripts/e2e_agent_profile.py` through the batch
verifier. Cover native empty/readiness transitions, alternative mappings, unchanged
external files, canonical task freshness, stable/duplicate identities, optional-module
permissions and generated MCP plus HTTP discovery. Keep the shared `agent-full`
profile independent of GrokBot, Claude, Codex or Hermes registration. Run strict
`crm doctor --require-profile agent-full` on the target configuration; never treat it
as a live model/connector evaluation or an authorization to send.

Release work must run the full source verifier before tagging, then
`python3 scripts/verify_release.py --version VERSION --console` against the published artifacts.
Download all five archives and SHA256SUMS into a private artifacts directory, then
run `python3 scripts/check_release_archives.py --version VERSION --directory DIR
--output REPORT.json`; missing/empty packages must fail.
This reuses the E2E batch with `--binary` and never invokes Go. Distinguish source
checks, packaged Linux CI, native-host installation and untested target execution.

Usage observability changes must run `scripts/e2e_usage.py` through the batch
verifier. Check completed outcomes (including response-budget errors), caller-only
isolation, audit-scoped workspace export, concurrent processes, worker execution,
retention, unavailable storage and payload exclusion. Use `scripts/export_usage.py`
for private operational evidence; exit 2 means empty/truncated, not full success.
Never infer call counts from per-record audits or receipts, or usage from scheduled
routines alone. Keep production reports and identifiers out of Git.

For host model comparisons, use `scripts/evaluate_agents.py` with explicitly pinned
scenarios and local trial/capture artifacts; follow `docs/AGENT-EVALUATION.md`.
Retain missing/failed/unknown runs, model/runtime/prompt/skill versions, reported
costs and sampled human reviews. Exit 2 is incomplete or synthetic, never live
acceptance. This helper executes no model and grants no spending/outbound authority.
Run the existing batch E2E, including `e2e_agent_evaluation.py`, after scorer changes.

For R2 pilot reporting, run `scripts/pilot_report.py --input PRIVATE_MANIFEST
--output NEW_PRIVATE_REPORT` following `docs/OPERATIONAL-PILOT.md`. Use a complete
authorized census and pinned commitment captures, preserve failures/unknowns and
report unknown costs as null. Exit 2 is incomplete/attention/synthetic, never a
completed live pilot. Keep each weekly input/report immutable. The standard batch
runs `e2e_pilot_report.py`; it does not contact a provider or verify real customers.

Operations-health changes must preserve `agent_ops.py health` as a read-only check:
no coordinator state creation/overwrite, no model calls, no alert sends or implicit
host scheduling. Test first deadlines, missed runs across midnight, stable alert
IDs, missing completion evidence, malformed inputs and verified empty sources.
Run `e2e_operations_health.py` through the standard batch. Exercise missing brain
and workspace roots before DB creation, loss of a root in a running HTTP service,
recovery, external read-only writes and rejection of unapproved derived fields.

Text-ablation changes must run `scripts/test_text_ablation_eval.py` through the
standard verifier. Preserve unknown adapter failures, complete denominators,
unconfigured-template rejection, output preflight and synthetic evidence labels.
Whole-corpus comparisons are not causal proof that an individual rule is removable.

For release documentation, update current version badges, product summary, role-based
guide index and an existing-installation upgrade prompt. Keep historical release
notes intact and make schema rollback requirements explicit. Package AGENTS.md and
all evaluator input files with binaries; verify the published installer with
`verify_release.py`. When updating the companion commercial site, reuse its
`scripts/generate-crm-overview.py --version VERSION --date YYYY-MM-DD`, visually
inspect all PDF pages, then build before testing prerendered output. Check desktop/
mobile copy and download flows. Commit/publish acknowledgements do not prove the
public page is updated: compare the served PDF hash and verify current page text.
Report host upgrade acknowledgement separately from actual live E2E acceptance.

Historical-action changes must run `scripts/e2e_historical.py` through the batch.
Preserve current visibility before replay, unique source references, evidence-bearing
reconciliation without dispatch authority, send attribution, privacy erasure, and
omitted-versus-zero command identity across CLI, HTTP, MCP and CSV imports.

Integrity and discovery changes must run `scripts/e2e_integrity.py` through the
standard verifier. Preserve exact monetary integers, explicit clearing, optimistic
versions, current scopes/visibility on patch replay and all valid custom-role tools.
For owner console changes, additionally run `python3 scripts/e2e_console.py BINARY`
with `scripts/browser-requirements.txt` and Chromium installed. Inspect its rendered
screenshots; test desktop/mobile, keyboard, loading/empty/error/recovery states,
linked opportunity titles and exact-payload approval. The Verify workflow runs this
as a separate required evidence job. Use `scripts/measure_mcp.py` for repeatable
role-specific discovery measurements; bytes are not billed model tokens.


For decision or offer performance changes, run `python3 scripts/benchmark_sales.py`.
Inspect all three sizes in artifacts/sales-scale.json. Report serial service
percentiles separately from full-cohort offer timings. Never infer host latency
or production throughput from these synthetic fixtures.
