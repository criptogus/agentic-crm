# Follow-through and multi-agent operation

Agentic CRM tracks commercial promises from verbatim source to verified receipt:
**source → commitment → action (immediate or scheduled) → human approval → single dispatch → receipt**.
The CRM contains **no connectors**: GrokBot ingests meetings/messages and sends
outbound messages through its own tools while the CRM enforces provenance, approvals,
single-attempt tokens and honest outcomes (`delivered`, `failed`, `unknown`).

| Step | Who does it | Tool call |
|---|---|---|
| Store verbatim meeting/message | Host agent | `crm_sources` (`op="record"`, `opportunity_id`, `entity_ids`) |
| Extract quoted promises (`us`/`them`) | Host model | `crm_commitments` (`op="save"`, exact quotes required) |
| Plan or schedule outbound message | Host agent | `crm_actions` (`op="plan"`, optional `scheduled_for` + `task`) |
| Ask human & record approval | GrokBot agent in chat (or separate `approver`) | `crm_actions` (`op="approve"`, `payload_hash`, `note`) |
| Open single send attempt | Host agent | `crm_actions` (`op="dispatch"`) → `dispatch_token` |
| Deliver via connector & report receipt | Host agent | `crm_actions` (`op="outcome"`, `receipt_ref` or `unknown`) |
| Measure follow-through | Any reader | `crm_reports` (`kind="fulfillment"` or `"summary"`) |

## Channels & Approval Policy

Supported channels: `email`, `whatsapp`, `sms`, `linkedin`, `x`, `telegram`, `slack`,
`discord`, `call`, `meeting`, `other`.

```json
{
  "execution": {
    "auto_approve": ["call"],
    "approval_hours": 72,
    "require_separate_approver": false
  }
}
```

- Set `"auto_approve": ["*"]` to skip approval gates on all channels.
- By default (`require_separate_approver: false`), when an action enters
  `awaiting_approval`, the GrokBot agent asks the human directly in chat and relays
  their confirmation with a non-empty `note` bound to the exact `payload_hash`.
- Set `"require_separate_approver": true` when an organization requires a separate
  `approver` principal to grant approvals.
- Replaying a `dispatch` key returns `send_authorized: false` for reconciliation
  only; `unknown` outcomes lock the action against blind resends until reconciled.
