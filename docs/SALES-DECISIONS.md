# Ordered offers and sales decisions

Use the learning module through the same crm_learning arguments over CLI, MCP or HTTP.
These features use local CRM data only. They never initiate contact or change approval policy.

## Ordered offers

Run `{"op":"offers","min_support":5}`. The first visible won-stage entry
dates the products listed on a won opportunity. A win is a proxy for purchase,
not proof of payment. Missing, invalid or future timestamps are counted in
`excluded_wins`. A later edit is never used as a purchase date.

For A → B, count each customer once, only when their first B is strictly after
their first A. Bundles, reverse order and repeats cannot add support.
The compatibility field `also_bought_to` now means **later**. Confidence is
support divided by all A customers. Lift divides this share by B prevalence
among all visible purchasing customers. Only supported pairs with lift above
one appear. The score basis is now `ordered_first_purchase_with_nps_adjustment`.
Neither this ranking nor lift estimates causal impact or individual probability.

Each rule also reports 30, 60, 90 and 180 day windows. Exclude customers who
already held B at A and those without a complete observation window, even if
they converted early. Count B through the inclusive deadline. Report eligible
and converted counts, rate and a 95% Wilson interval. No eligible customers
means null rate and interval. These descriptive intervals do not correct for
rule selection, missing history or differences in customer mix.

## Record a decision and a reported result

Writes require learning:write, learning:read and opportunities:read. Reads
require both read scopes. Current opportunity visibility applies on every
request including retries. Replace the synthetic IDs below with visible IDs.

```json
{"op":"record_decision","key":"choice-1","sales_decision":{"opportunity_id":"opp-1","action":"offer","product":"seat"}}
```

Use a catalog product for offer. Omit product for follow_up, wait or skip.
Keep the returned value.decision_id. A new decision captures the stage,
actor and time. Its outcome stays unknown until explicitly reported.

```json
{"op":"record_decision","key":"result-1","sales_decision":{"opportunity_id":"opp-1","decision_id":"returned-id","outcome":"accepted"}}
```

Accepted, rejected and no_response are agent reports. They do not establish
delivery, a sale, consent or revenue. Never infer no_response from an
unreconciled action. Reuse the same key and payload on retry. A second
result under another key is refused. No correction workflow exists yet.

```json
{"op":"decisions","opportunity_id":"opp-1"}
```

Returns the newest 100 decisions, with truncated=true if older entries exist.
The store creates two additive tables on open. Back up before upgrade.
Run python3 scripts/verify.py for synthetic regression coverage.
