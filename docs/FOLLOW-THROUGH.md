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

