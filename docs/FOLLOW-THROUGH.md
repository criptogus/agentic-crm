# Follow-through and multi-agent operation

Agentic CRM tracks commercial promises from verbatim source to verified receipt:
**source → commitment → action (immediate or scheduled) → owner approval (in approval mode) → single dispatch → receipt**.
The CRM contains **no connectors**: GrokBot ingests meetings/messages and sends
outbound messages through its own tools while the CRM enforces provenance, approvals,
single-attempt tokens and honest outcomes (`delivered`, `failed`, `unknown`).

| Step | Who does it | Tool call |
|---|---|---|
| Store verbatim meeting/message | Host agent | `crm_sources` (`op="record"`, `opportunity_id`, `entity_ids`) |
| Extract quoted promises (`us`/`them`) | Host model | `crm_commitments` (`op="save"`, exact quotes required) |
| Plan or schedule outbound message | Host agent | `crm_actions` (`op="plan"`, optional `scheduled_for` + `task`) |
| Approve the exact text (approval mode) | The owner, with the owner approval key, in the owner console or CLI | `crm_actions` (`op="approve"`, `payload_hash`, `decision`) |
| Open single send attempt | Host agent | `crm_actions` (`op="dispatch"`) → `dispatch_token` |
| Deliver via connector & report receipt | Host agent | `crm_actions` (`op="outcome"`, `receipt_ref` or `unknown`) |
| Record a send that already happened | Host agent | `crm_actions` (`op="record_historical"`) — record only; never authorizes or performs delivery |
| Measure follow-through | Any reader | `crm_reports` (`kind="fulfillment"` or `"summary"`) |
| Track follow-up obligations, triage unmatched contacts, read the single panel | Any agent | `crm_tasks` (`kind="follow_up"`), `crm_contacts` (`op="triage_add"`/`"triage_list"`), `crm_reports` (`kind="panel"`) — see [FOLLOWUP-TRIAGE-PANEL](FOLLOWUP-TRIAGE-PANEL.md) |

## Channels & approval modes

Supported channels: `email`, `whatsapp`, `sms`, `linkedin`, `x`, `telegram`, `slack`,
`discord`, `call`, `meeting`, `other`.

Approval modes (`approval` default, `autonomous` within outbound guards,
`always_ask`, weaker `allow_chat_approval`, `require_separate_approver`) are
defined in [APPROVAL-MODES](APPROVAL-MODES.md).

Actions that need no human approval record `basis: "rule"`, the configured
`rule_ref` and exact `payload_hash`. Dispatch records the currently applicable
rule if policy changed after planning. Owner decisions record `basis: "owner"`
(or `"external"` with an authority reference).

Replaying a `dispatch` key returns `send_authorized: false` for reconciliation
only. An `unknown` outcome also blocks replacement planning, activation and dispatch
to the same recipient/channel with equivalent subject/body or the same commitment.
The `outcome_unknown` error persists until reconciliation to `delivered` or `failed`
(CRP-11, CRP-17; record-level checks in `scripts/crp_check.py`).


## Import historical evidence without sending

`crm_actions op=record_historical` records a past external attempt. It requires
`actions:plan` and `opportunities:read`, current visibility of the opportunity,
a stable namespaced `external_ref`, a past `occurred_at`, recipient and body.
`delivered` requires a `receipt_ref`; `failed`/`unknown` require explanatory
`detail`. These are source assertions, not independently verified delivery.
Experiment IDs and variants are rejected: historical imports cannot establish
experimental assignment or results. Generic descriptive tags remain supported.

The result is marked `historical: true`. It contains no dispatch token and never
authorizes delivery, including when its outcome is `failed`. A source reference
can be recorded only once; retry the same key/payload to recover its original
result. A different key with the same reference fails instead of duplicating it.
Historical timestamps are retained in the attempt's `started_at`; creation and
recording timestamps describe the actual import time.

An imported `unknown` blocks equivalent replacement sends until reconciled. Use
`crm_actions op=reconcile_historical` with `historical_outcome` containing:

```json
{
  "action_id": "ACTION_ID",
  "expected_updated_at": "CURRENT_ACTION_UPDATED_AT",
  "outcome": "failed",
  "receipt_ref": "provider:reconciliation-evidence-id",
  "detail": "Provider records confirm that the historical attempt was not delivered."
}
```

Only `delivered` or `failed` are accepted, both with evidence and a reason.
This requires `actions:plan`, `actions:read`, `opportunities:read` and current
opportunity visibility, including before cached replay after a handoff. It never
uses `dispatch`/`outcome` or accepts a synthetic token. The original outcome is
retained in `historical_outcome_history`; the original send attribution and count
are preserved. The command audit identifies the reconciliation actor. Repeated
keys are idempotent; stale revisions and changes to an already final outcome fail.
Subject erasure also redacts the historical reference and reconciliation history.

## Updating opportunity amounts

For JSON opportunity updates, omitting `amount_minor` preserves the stored amount.
Explicit integer zero clears it; null, duplicate fields and noncanonical spelling
of `amount_minor` are rejected. Line items retain control of their computed total.
The omission/zero distinction is part of command identity: changing that intent
under the same key fails. Native Go callers and CSV imports retain explicit-zero
semantics. This does not change other fields to partial-update semantics: preserve
fields such as owner when preparing a full opportunity update.

Old persisted commands whose zero field was omitted from serialization may now
fail closed with an idempotency conflict. Inspect the stored opportunity/result
before choosing a new key; do not blindly replay a financial change. No database
schema migration is required. These operations require v0.23.0 or later; the v0.22.0 binary
does not implement them. Validate deployment separately from synthetic E2E.

## Delivery evidence in fulfillment reports

The `delivery_evidence` counts partition visible delivered actions. A supplied
receipt reference counts as `agent_reported` or `historical_reported`.
Missing or inconsistent final attempt evidence counts as `missing_receipt`.
Only a signed delivery attestation accepted from the configured independent
email verifier counts as `provider_confirmed`. A receipt string alone is insufficient. Unknown actions remain outside
these counts. Never use the operational on-time rate as a verified delivery rate.
A fulfilled commitment with a due date but an invalid completion timestamp
stays in the denominator, appears as `fulfilled_time_unknown` and needs review.

### Coordinated contact

For [objective jobs](AGENT-OPERATIONS.md), include both `objective_key`
and `objective_expires_at` in the plan. Approval covers both values.
Scheduling must precede expiry. A worker failure before any dispatch leaves
the key unused. After a grant, even a different agent, opportunity or message
cannot dispatch again with that key in this database. Reconcile via the
original attempt. Hosts must forward the binding and honor replay suppression.
This cannot guarantee exactly-once delivery at an external provider.

Even without a binding, an in-flight or unresolved attempt blocks equivalent
content to the same recipient on the same channel and any replacement for
the same commitment across channels.

### Independent email delivery verification

This optional adapter trusts a separate host service that independently checks
final delivery with the provider. No provider account is connected by default.
The owner pins its RSA public key (2048 to 4096 bits, base64 DER SubjectPublicKeyInfo)
in `execution.email_verifier_spki_base64`. Keep the signing key inaccessible
to the CRM, sending agents and webhook callers. Never let an agent supply a
key or request signatures over arbitrary claims. Clear the pin and restart all
clients to revoke new confirmations. Accepted history retains the verifier
fingerprint, signature and verification time.

The verifier must authenticate the provider event, check the tenant, account,
recipient and original immutable dispatch correlation, and accept only final
delivery. Never treat queued, sent, bounced or timed out as delivered. Use a
stable provider/account/message receipt reference unique in the workspace.
Sign the UTF-8 bytes of these five lines joined by LF with no trailing newline
using RSA PKCS#1 v1.5 with SHA-256. Digests are lowercase hex.

1. `crm-email-delivered-v1`
2. CRM action ID
3. Approved payload hash
4. SHA-256 of the original dispatch token
5. SHA-256 of the exact receipt reference

The trusted host pairs the original dispatch result (`grant`) with an `event`
containing `version` 1, `status` delivered, `action_id`, `payload_hash`,
`token_sha256`, `receipt_ref` and standard base64 signature `email_proof`.
Use a private pipe through `python3 scripts/email_receipt.py` to the matching
CRM binary's `call --tool crm_actions` command under the original scoped identity.
Both streams contain secrets. Never log them. Check every exit status and
confirm the stored verifier fingerprint. Only the CRM verifies the signature.
The adapter has no network or send operation.

After timeout retain the dispatch token privately, record unknown and wait
for evidence. Replaying the same event uses a stable command key. A new command
cannot reuse a verified receipt. A matching late proof can upgrade an existing
agent report without changing its recorded delivery time. Never retry delivery
on a verification error. Test with `python3 scripts/e2e_followthrough.py /path/to/crm`
using OpenSSL and disposable keys. Live provider authentication and pilot
channel selection require separate acceptance.
