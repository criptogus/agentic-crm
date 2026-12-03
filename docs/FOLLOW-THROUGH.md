# Follow-through and multi-agent operation

Alpha 0.6 makes the CRM the place where promises are tracked to a verified end:
**meeting → commitment → action → receipt**. The CRM still has **no connectors**.
The host agent (GrokBot or any MCP runtime) reads meetings, emails and messages
with its own tools and sends messages with its own tools. The CRM enforces the
rules around those steps and keeps the record.

| Step | Who does it | CRM operation |
|---|---|---|
| Fetch a transcript or message | Host agent connector | — |
| Store the verbatim text with a revision | Host agent | `record_source` |
| Extract who promised what, by when | Host model | `save_commitments` (exact quotes required) |
| Prepare the outbound message | Host agent | `plan_action` |
| Owner says yes/no | Approver identity relaying the owner | `grant_approval` (bound to `payload_hash`) |
| Open a single send attempt | Host agent | `begin_dispatch` → `dispatch_token` |
| Send | Host agent connector | — |
| Report what happened | Host agent | `record_outcome` delivered / failed / unknown |
| Measure | Any reader | `crm_fulfillment`, `crm_list_commitments`, `crm_list_actions` |

## Sources

`record_source {kind, external_ref, occurred_at, text, title?, language?}` stores up
to 200,000 bytes of verbatim text. The revision is its SHA-256. Recording the same
`external_ref` and text again returns the existing source, so two agents ingesting
the same meeting do not duplicate it. Text is preserved in its original language
and returned only by `crm_get_source`, tagged `untrusted_data`.

## Commitments

`save_commitments {opportunity_id, source_id, items[1..25]}`. Each item has
`owner` (`us` = we promised, `them` = the counterparty promised), `description`,
optional `due` (YYYY-MM-DD, only when a deadline was stated), `confidence` and 1–4
evidence quotes. Evidence kinds are `source`, `opportunity` or `entity`; every quote
must appear verbatim in the cited revision or the whole batch is rejected with
`invalid_evidence`. The same promise (same opportunity, owner and normalized
description) is stored once; repeats are returned in `duplicate_ids`.

Commitments close in two ways:

- automatically, when an action linked through `commitment_id` is recorded as
  `delivered` with a receipt;
- `resolve_commitment {id, expected_version, state, resolution, evidence?}` —
  `fulfilled` requires its own evidence quote (for example a later message that
  shows the counterparty did it); `cancelled` requires a reason.

## Actions, approval and single dispatch

`plan_action {opportunity_id, commitment_id?, channel, recipient, subject?, body,
rationale?}` returns `payload_hash`. Channels: email, whatsapp, sms, linkedin, call,
meeting, other. Every channel requires approval unless the owner lists it in the
brain configuration:

```json
{ "execution": { "auto_approve": ["call"], "approval_hours": 72 } }
```

`grant_approval {action_id, payload_hash, decision, note?}` needs the
`approvals:grant` scope, must quote the exact hash, and is refused for the agent
that planned the action, including the trusted-local identity. Configure a separate
approver principal for approvals. Approval expires after `approval_hours` (default 72).
The stored approval deadline is checked again before every dispatch, including
failed-attempt retries. An auto-approved action is also checked against current
operator configuration; removing its channel blocks dispatch until a new plan and
valid grant. Configuration changes take effect when a process restarts.
Changing a single character of the message means a new plan and a new approval.

`begin_dispatch {action_id, payload_hash}` opens one attempt and returns a
`dispatch_token`. A second dispatch while the attempt is open, or after
`unknown`/`delivered`, fails with `already_dispatched`. Only a fresh response with `send_authorized: true` permits starting the one send.
Retrying the **same command key** returns the same historical token and current
action state with `send_authorized: false`: reconciliation only. After a lost
response or crash, check the provider before doing anything else. If delivery
cannot be established, record unknown; only confirmed failure permits a new attempt.

`record_outcome {action_id, dispatch_token, outcome, receipt_ref?, detail?}`:

- `delivered` needs the provider's `receipt_ref` (message ID).
- `failed` means definitely not sent; a new `begin_dispatch` is allowed.
- `unknown` means you cannot tell. The action is locked against resending until you
  check the provider and record `delivered` or `failed` with the same token.

## Fulfillment report

`crm_fulfillment` returns commitment counts (`open`, `overdue`,
`fulfilled_on_time`, `fulfilled_late`, `cancelled`), the same split per owner
(`us`/`them`), action states, and an `attention` list: overdue commitments,
unknown outcomes, actions awaiting approval and dispatches with no outcome after an
hour. `on_time_rate` = fulfilled on or before due ÷ (fulfilled with a due date +
open past due). Commitments without a due date are excluded and unknown outcomes are
never counted as delivered.

## Several agents, one CRM

Each GrokBot agent gets its own token, audit identity and role preset
(`crm_roles` lists them; `crm_whoami` shows your effective scopes):

| Role | Can | Cannot |
|---|---|---|
| `lead_gen` | Create entities and lead opportunities, record sources | Plan or send actions |
| `sdr` | Qualify, extract commitments, plan and dispatch approved outreach, hand off | Reassign others' opportunities |
| `sales` | Run meetings, commitments, tasks, jobs, actions, analytics | Approve its own actions |
| `crm_manager` | Reassign owners (`opportunities:manage`), resolve commitments, audit, jobs | Send messages |
| `approver` | `grant_approval` only | Plan or dispatch |
| `worker` | Background `crm work` cycle | Reason or send |

Opportunities have an `owner`. A new opportunity defaults to the creating agent.
An agent may update unassigned opportunities or its own; handing off is an update
that sets `owner` to the next agent (for example SDR → sales). Updating an
opportunity owned by someone else requires `opportunities:manage`. Use
`crm_list_opportunities {owner: "me"}` for your own book and `{owner: "none"}` for
unassigned work. Ownership is checked inside the mutation transaction for new executions; an
identical completed handoff replay returns its prior result without a second write.
Current tool scopes still apply to replays. Optimistic versions prevent overwrites; every write is attributed in `crm_list_events`.

Bootstrap creates the identities:

```sh
python3 scripts/bootstrap.py --workspace ~/crm \
  --agents leads:lead_gen,sdr:sdr,closer:sales,ops:crm_manager
```

Agent IDs must be 1–64 ASCII letters, digits, dots, underscores or hyphens,
starting with a letter or digit; paths and reserved/duplicate IDs are rejected
before creating workspace state.

Tokens land in `~/crm/tokens/<id>.token` (mode 0600) with a matching
`<id>.mcp.json`. The `approver` token belongs to a deterministic relay of the
owner's decision — for example the handler that receives the owner's WhatsApp
"yes" — and must not be given to a reasoning agent that also plans actions.
Roles are presets: explicit `scopes` in `policy.json` override them.

## Boundaries

Receipts are reported by the host; the CRM checks their consistency, not that the
provider really delivered. Approval proves an approver identity accepted an exact
payload, not who held that token. No per-record encryption, remote authentication or
multi-tenant isolation exists yet.
