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

The owner chooses how much the agents may do alone, like the permission modes of a
coding agent. Full guide: [APPROVAL-MODES](APPROVAL-MODES.md).

```json
{
  "execution": {
    "mode": "approval",
    "auto_approve": ["call"],
    "approval_hours": 72
  }
}
```

- `"mode": "approval"` (default): every action waits in `awaiting_approval` except
  channels in `auto_approve` (`"*"` for all). Only the owner's approval key (role
  `approver`) can approve; an agent that tries gets `forbidden`.
- `"mode": "autonomous"`: actions are `ready` at once and agents dispatch within the
  outbound guards (contact hours, caps, opt-outs, human takeover), except channels in
  `always_ask`, which still wait for the owner.
- `"allow_chat_approval": true` is the weaker legacy flow: an agent shows the human
  the exact text in chat and records their answer with a non-empty `note`. The CRM
  cannot prove a person said yes, so keep it off unless you accept that.
- `"require_separate_approver": true` additionally forbids the planning identity from
  approving its own action when chat approval is on.
- Actions that need no human approval (autonomous mode or `auto_approve`)
  record an approval with `basis: "rule"` naming the configured rule in
  `rule_ref` and the exact `payload_hash`; owner decisions record
  `basis: "owner"` (or `"external"` with an authority reference).
- Replaying a `dispatch` key returns `send_authorized: false` for reconciliation
  only; an `unknown` outcome locks the action against blind resends and also
  blocks planning or dispatching a replacement to the same recipient and
  channel (equivalent body, or the same linked commitment) with
  `outcome_unknown` until it is reconciled to `delivered` or `failed`.
