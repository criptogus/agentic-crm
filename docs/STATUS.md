# Implementation status — alpha 0.13

Primary client: AI agents (GrokBot). Product language: English. Optional browser
console: local inspection/debugging, never required for operation.

## Implemented in alpha 0.13 (outbound and learning)

- Contact rules (`contact`): recipient-time-zone hours and weekdays, daily cap per
  agent, spacing and weekly cap per recipient, reply exemption; checked at plan and
  dispatch. Opt-outs (hashed, any format, cancel pending) and human takeovers always on.
- `crm_contacts`: rules, list check (opted_out, customer, open_opportunity,
  recently_contacted, ok), opt-out, takeover.
- `crm_learning`: message tags and responses, performance by dimension with Wilson
  intervals, CRM-assigned sticky A/B variants with Bonferroni-corrected decisions,
  ICP/anti-ICP and fit score (protected attributes refused), conversation reviews with
  quote-checked rubric plus deterministic metrics, won-vs-lost benchmark, coaching and
  weekly learning report. 18 tools. Schema v11.
- Guide: [OUTBOUND-AND-LEARNING.md](OUTBOUND-AND-LEARNING.md); agent skill
  `skills/outbound-operator`.

## Implemented in alpha 0.12 (adoption)

- `crm import-suggest` (Markdown or CSV) proposes field mapping, a pipeline with
  open/won/lost categories and typed fields; sensitive columns excluded.
- `crm import` dry run / `--apply`: idempotent upsert by `external_ref`.
- `crm shadow-report`: field-level divergence between source and CRM.
- `crm assign-ids`: stable IDs written into notes (external brains need consent).
- External approval authorities (`execution.external_authorities`).
- Optional `modules`; `crm_search fields`; `doctor` with identity and policy health,
  available in policy mode.
- Coexistence shim example with fallback rate; release workflow with binaries.
- Guide: [ADOPTION.md](ADOPTION.md).

## Implemented in alpha 0.11 (privacy, LGPD, isolation)

- Configurable `access` levels: blocked, confidential (scope `brain:read_confidential`)
  and hidden statuses; quoted `type` values accepted.
- Per-agent brain projections in `policy.json` (`allow_folders`, `deny_tags`,
  `fields`) applied at every brain read, with no data copies.
- Read audit of record reads and refusals, `crm_reports kind=access_audit`.
- Event metadata filtered by the opportunity of each record and entity visibility.
- `crm subject-export` / `crm subject-erase` for LGPD/GDPR requests.
- Isolated mode: `crm mcp|call --remote URL --token-file` forwards to `crm serve`
  without touching workspace files.
- Scope × tool matrix test over every tool and operation. Schema v10.
- Guide: [PRIVACY-AND-ISOLATION.md](PRIVACY-AND-ISOLATION.md).

## Implemented in alpha 0.10 (GrokBot streamline)

- **16 typed MCP tools + 3 MCP resources** (`crm://status`, `crm://schema`,
  `crm://playbooks`), replacing the fragmented 35-tool + 20-subcommand surface.
- **Unified `Actions` lifecycle**: merges legacy `Drafts` and `Jobs` into `actions`
  (schema v9). Actions support immediate planning or `scheduled_for` + canonical
  `task` revalidation, durable worker leases, retries/backoff, cancellation with
  strict team visibility checks, approval, single-dispatch tokens and receipts.
- **Direct human-in-the-loop approval inside GrokBot**: by default, agents with
  `approvals:grant` (`sdr`, `sales`, `crm_manager`) ask the human directly in chat
  and record confirmation via `crm_actions` `op=approve` with `payload_hash` and a
  mandatory `note` (`auto_approve: ["*"]` skips gates; `require_separate_approver`
  enables strict two-identity separation).
- **Event-driven GrokBot wake-up**: `crm work` delivers deduplicated loopback wake
  digests (`wake.url`, `cooldown_seconds`) only when open signals, ready actions or
  attention items exist — zero idle LLM polling.
- **Rich opportunity context & B2B contacts**: `Deal.contact_ids[]` alongside
  `entity_id`; `Source.opportunity_id` & `entity_ids[]` with separate SQLite `body`
  column (metadata lists never load transcripts into RAM); `crm_get_context` returns
  opportunity, linked entities/contacts, recent meetings/messages, open commitments,
  recent actions and timeline in one call.
- **Idempotent native entity & playbook writes**: `crm_save_entity` creates and
  updates `person`, `organization` and `playbook` Markdown notes with `(actor, key)`
  idempotency and `expected_revision` checks; `ScanBrain` caches unchanged files by
  `(mtime, size)`.
- **Expanded channels**: `email`, `whatsapp`, `sms`, `linkedin`, `x`, `telegram`,
  `slack`, `discord`, `call`, `meeting`, `other`.
- **Flexible reasoning insights**: 1-step `save` or 2-step `reserve` + `save`;
  `used_tokens` and `cost_micros` are optional, and unused reservations are refunded.
- **Zero-Python runtime operation**: native `crm setup` and `--token-file` (mode
  `0600` enforced in Go); `context.Context` cancellation + instant pub/sub wakeup in
  `crm_events`.
- **Encrypted `age` backups & restore**: consistent `VACUUM INTO` snapshots, manifest
  checksums, rotation and `crm verify-backup` / `crm restore` validated on schema v9.

## Current boundaries

- No built-in external connectors or LLM client: GrokBot supplies model inference and
  channel connectors.
- External Markdown brains and external JSON task snapshots remain read-only.
- Single-host loopback security boundary; not a public multi-tenant cloud service.
