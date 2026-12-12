---
name: crm-ingest
description: Ingest new or changed authorized connector records into Agentic CRM with stable identities, replay-safe writes and committed checkpoints. Use for inbound leads, messages, meetings and approved source sync jobs.
---

# Incremental intake

Read the assigned routine in the private operations manifest and the shared
`docs/AGENT-OPERATIONS.md` contract. A due intake job is work even when the CRM
contains no opportunities. Do not invent a source, endpoint, recipient or credential.

1. Verify your actual identity/scopes, source binding, approved data scope and
   budget. Missing connector/authority is a blocker; never impersonate the OS owner.
2. Query new/changed source items using the last committed provider cursor. Use
   metadata/change detection without a model when supported. No changes means idle.
   A first run needs an explicit bounded historical window; never ingest an entire
   mailbox or vault by default. Page only within the assigned item/time budget.
3. Keep stable source IDs and revisions. Resolve an existing CRM entity/opportunity
   before creating one. Names alone do not prove identity. Preserve external brain
   ownership: do not copy every note into native memory or write external notes.
4. Map authorized data through current MCP schemas:
   - Native person/organization: `crm_save_entity` with current revision; the
     `lead_gen` role has `brain:write`. Other roles route this step to its owner.
   - Opportunity: `crm_save_opportunity`, current ID/version when updating; preserve
     existing ownership and stage unless evidence justifies a transition.
   - Message/transcript: `crm_sources op=record`, linked IDs when resolved. Record
     opt-outs/contact restrictions through `crm_contacts` before any follow-up.
   - Site lead: `crm_marketing op=capture` only if enabled and permitted, with actual
     source consent and attribution. Do not manufacture consent or attribution.
5. Use stable keys derived from provider, stream, record ID, revision and operation
   (hash identifiers when needed). Reuse the same key/payload after interruption.
   Save a compact mapping from source ID to CRM ID; do not use random keys per poll.
   CRM source text deduplication is useful but not a substitute for source identity.
6. Keep the CRM receipts for the batch. Advance the cursor only after every item
   represented by that cursor is durably reconciled. On partial failure, retain the
   old checkpoint or commit only a known contiguous processed prefix; replay keys
   make retries safe. Never skip failed items merely to empty a queue.
7. Emit a durable qualification/handoff/next-step reference when new commercial
   work was created. The receiving role decides the commercial action. Saving a
   contact alone is not evidence that the opportunity was qualified or followed up.
8. Finish with counts, opaque source/checkpoint identifiers, CRM receipt references,
   next owner/trigger and blockers. Keep raw content and credentials out of scheduler
   state, job names, public logs and repositories. No sending as part of import.

CSV/Markdown bulk `import-suggest`, `import --apply` and schema changes are owner
bootstrap workflows described in `docs/ADOPTION.md`, not a reason for a scoped
agent to bypass policy. Incremental host imports use existing MCP permissions.

## Read-only JSON entity feeds

For an authorized SQLite change feed follow [the projection contract](../../docs/JSON-BRAIN.md).
Use the existing publisher and its checkpoint. Verify the namespace, revision,
visibility of an approved ID and unchanged task authority after publication.
Treat zero changes as idle even on explicit refresh. Never recreate a missing
external ID in native memory or clear a lock without checking its owner.
