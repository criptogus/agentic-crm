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
result under another key is refused.

```json
{"op":"decisions","opportunity_id":"opp-1"}
```

Returns the newest 100 decisions, with truncated=true if older entries exist.
The store creates two additive tables on open. Back up before upgrade.
Run python3 scripts/verify.py for synthetic regression coverage.

## Correct a reported result (schema 22)

Read `decisions` first. Only the original reporter with current write access
can append a correction. Use the returned `report_revision` and a new key.
A quote answer alone has no report revision and cannot be corrected here.

```json
{"op":"record_decision","key":"fix-1","sales_decision":{"opportunity_id":"opp-1","decision_id":"returned-id","outcome":"rejected","corrects_revision":1,"correction_reason":"entry_error"}}
```

Use `entry_error` for mistakes or `new_evidence` for a changed assessment.
The first report is revision 1. Each correction must change the outcome.
On a stale revision, reread and review before deciding whether to resubmit.
For transport retries use the identical payload and key. History retains the
first report and every correction. The decisions view shows the latest report,
its timestamp, revision, last reason and the original outcome after correction.
Quote answers remain independent. Reconciliation compares the latest report
with the recorded quote answer. These changes never authorize outreach.
Back up before opening with schema 22. Older binaries need their own restored
pre-upgrade copy. Preserve the upgraded database for any later reconciliation.

## Versioned offers and automatic reconciliation

Supply optional immutable identifiers when creating a decision. Record the actual
model release and strategy revision used by the host. Leave unavailable values
absent. These labels are self-reported and cannot be edited by a result command.
Use 1–128 ASCII characters starting with a letter or digit, followed by letters,
digits or `._:/@+-`. Never include credentials, prompts or customer details.

```json
{"op":"record_decision","key":"choice-2","sales_decision":{"opportunity_id":"opp-1","action":"offer","product":"seat","model_version":"synthetic/model@2.1","strategy_version":"expansion-v3","quote_id":"quote-v2-id"}}
```

Bind at most one decision to each exact quote ID before sending, while awaiting
approval or approved. The opportunity and product must match. Binding and seeing
quote details require the revenue module and revenue:read. A revised quote needs
a new binding. Existing unlinked decisions are never matched by guesswork.

When crm_revenue quote_status records accepted or declined with a receipt
reference or source, the same transaction stores accepted or rejected for the
linked decision. A send, internal approval, expiration or silence cannot settle it.
The CRM trusts the recorded status and does not independently verify the provider.
No receipt text is copied into the decision. The read contract is:

| reconciliation | outcome | Agent handling |
| --- | --- | --- |
| unconfirmed | Agent report or unknown | Await evidence |
| quote_only | Quote answer | Count once as a recorded answer |
| matched | Both agree | Count once |
| conflict | Current agent report | Review quote_outcome separately and exclude from training |

Without revenue visibility, only the current agent report and its revision metadata or unknown is shown.
Two additive tables store version context and quote answers on database open.

## Scale baseline

Run `python3 scripts/benchmark_sales.py` to create artifacts/sales-scale.json.
The command checks result identities, support counts and sample completeness.
Local synthetic run on macOS arm64, Go 1.27.1, 2026-12-12:

| Opportunities | Decision read p95 | Report write p95 | Ordered offers |
| ---: | ---: | ---: | ---: |
| 10,000 | 233 µs | 370 µs | 27.84 ms |
| 100,000 | 195 µs | 282 µs | 306.28 ms |
| 1,000,000 | 183 µs | 212 µs | 3,125 ms |

Decision tests use one initial decision per opportunity, owner-scoped in-process
service calls, one warm-up and 30 serial samples per operation. Offers use a
separate database, 40% won deals, three products, unrestricted visibility and
one customer lookup over the whole cohort per size. Timings exclude setup,
network and process startup. Small sample variation is expected. The offer
scan remains linear for this mix. Test segment cardinality and concurrent
traffic before setting deployment latency targets.

### Indexed customer lookup

The same synthetic benchmark after indexing opportunity categories and open
customer keys measured 14.68 ms at 10,000 deals, 168.59 ms at 100,000 and
1,860 ms at one million. These are single observations on macOS arm64,
excluding first-open index construction. They are not a deployment latency
guarantee. The all-customer purchase cohort still scales with wins.

On first open SQLite builds the additive `deals_offer_bucket` index under the
migration transaction. Allow disk and maintenance time for that build. The
database remains schema 22. Rehearse upgrades with an isolated copy first.
A targeted query considers every visible won purchase for statistical support
and checks visible open deals only for that customer. A different department
at the same customer still requires coordination. Department labels do not
grant visibility. A hidden deal cannot be disclosed through a block reason.
No visible conflict is not permission to send. The approval and dispatch
checks still apply.

## Policy and cost attribution (schema 21)

At creation, a decision may also include `"policy_version":"sales-v3"` and
`"cost_microusd":12500` ($0.0125). Use the same identifier rules as model
versions. Cost is a reported observation, with no billing or budget effect.
Supply an integer from 0 through 9007199254740991. Missing cost stays unknown
even after migration. Never fill missing costs with zero in aggregate reports.
Writing or viewing costs requires the revenue module and revenue:read in
addition to normal decision access. An outcome cannot revise these fields.
Back up the workspace before upgrading. Restore the pre-upgrade backup for
older binaries that refuse schema 21.

## When to review an offer

Ask `crm_learning` for `{"op":"next_action","customer":"visible-id"}`.
Before returning an eligible offer, the agent service requires commitments:read.
Without it, the result is wait with commitment_visibility_required.

For visible open commitments on opportunities where the customer is the primary
entity, `timing` prioritizes overdue items, today's items, unclear dates and then
the nearest future date. Dates use UTC. The response references one commitment
ID and version without its text. Check that version again before acting.
A future commitment returns wait. An overdue, due or undated commitment requires
internal review. Changed or unsupported evidence requires review without
promoting an offer. Resolving a commitment triggers no action by itself.

The review_now state means the visible commitment check found no hold.
It does not prove complete coverage, determine the ideal outreach time or
grant permission to contact. Respect any earlier declaration expiry and
recompute when source, policy, visibility or commitment state changes.
