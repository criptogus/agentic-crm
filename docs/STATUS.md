# Implementation status — alpha 0.10

Primary client: AI agents (GrokBot). Product language: English. Optional browser
console: local inspection/debugging, never required for operation.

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
