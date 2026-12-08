# Sales loop — calls, playbooks, proposals

The transcript -> coaching -> next steps -> proposal loop as first-class
records. All three reuse the existing evidence and approval machinery; nothing
here sends anything by itself.

## Calls (`crm_sources` op=call, op=calls)

A call record wraps an ingested source of kind `call` or `meeting`:

- `source_id` — the transcript source (verbatim text stays in `sources.body`);
- `opportunity_id` — defaults to the source's link;
- `entity_ids` / `participants` — who was on the call;
- `outcome` — `completed`, `no_show`, `rescheduled`, `cancelled`;
- `summary`, `duration_minutes`, `owner`.

One record per source: re-saving bumps `version`. `op=calls` lists calls;
`op=calls` with `call_id` returns the joined context — the call, its source,
every commitment extracted from that transcript and the review id — closing the
loop in one read. `crm_get_context` also includes the opportunity's calls.

Visibility follows the linked source and opportunity, same as reviews.

Typical flow: ingest transcript (`op=record`) -> `crm_commitments op=save`
exact-quote commitments -> `op=call` the outcome -> `crm_learning op=review`
coaching scores -> commitments become `crm_actions` plans.

## Playbooks (`crm_learning` op=playbook, activate_playbook, playbooks)

Versioned sales/SDR/outbound playbooks stored in SQLite, complementing the
Markdown playbook entities in the brain:

- `op=playbook` appends a **draft** version for a `slug` (kind: sales, sdr,
  outbound, account_management, other). Content is Markdown plus optional
  ordered `steps` and `evidence` refs (`source`, `opportunity`, `entity`) that
  must resolve — a playbook is traceable to the calls and deals behind it.
- `op=activate_playbook` promotes one version to `active` and archives the
  previous active version of the same slug. Drafts are never auto-published.
- `op=playbooks` lists versions, optionally filtered by `playbook_slug`.

Use `playbook-author` style drafting in the agent, save the draft, review the
diff, then activate deliberately.

## Proposals (`crm_revenue` op=proposal, decide_proposal, proposal_status, proposals)

Customer-facing proposal documents rendered **deterministically** by the CRM
from an approved or sent quote, the opportunity and the product catalog:

- pricing rows always come from the quote payload — agent `sections` are
  narrative only and cannot alter numbers;
- `op=proposal` creates version N+1 in `awaiting_approval` with a
  `payload_hash` binding the exact Markdown;
- `op=decide_proposal` approves/rejects with the hash + human note
  (separate approver when `execution.require_separate_approver`);
- `op=proposal_status` records `sent` / `accepted` / `declined` / `expired`
  with `receipt_ref` or `source_id` proof for customer answers — same rules as
  quotes.

A new quote version supersedes open proposal versions of the opportunity.
