# Relationship and product intelligence

Status: data, relationship observation and deterministic fit foundations implemented, 2026-12-05.
Not shipped in v0.20.0. The full roadmap below remains incremental.
Primary consumers are AI agents using structured tools; an optional person card
may render the same scoped result. No separate human-first workflow is required.

## Implemented foundation increment

- `crm_revenue op=catalog` exposes validated optional `family`, `format` and
  string `attributes` on existing products. Catalog configuration remains owner-managed.
- `crm_revenue op=product_history customer=<entity-id>` returns visible current
  opportunity products and quote-version snapshots, including quote state, quantity,
  price and currency. It labels the basis explicitly; use the separate immutable `commercial_history`
  for recorded commercial events. Maximum 200 rows with a truncation flag.
- `crm_learning op=relationship entity_id=<id> days=90` returns visible source counts
  by channel and up to 100 source/revision/time references. It requires learning,
  brain and source read permissions, filters before aggregation, and source-backed relationship observations. Only an active unambiguous declared
  preference sets `preferred_channel`; frequency is not a preference or response rate.
- `crm_learning op=offers` now declares its heuristic score basis, supporting and
  eligible customer counts and `purchase_probability=null`. Hidden opportunities
  and projected-out customer entities cannot contribute to its association cohorts
  or reveal an open opportunity through the coordination block.

All new reads use the existing CLI, MCP and HTTP boundaries, response budgets and
read auditing. Modules remain opt-in. The existing `scripts/verify.py` command runs
new generic catalog, profile/privacy, quote-history and recommendation scenarios
inside `scripts/e2e_revenue_marketing.py` through all three transports. Additional
unit cases cover revoked source visibility, time windows, evidence truncation,
catalog validation and historical quote prices after catalog changes.

Implemented subsequent increments: [commercial event ledger](COMMERCIAL-EVENTS.md),
[source-backed observations](RELATIONSHIP-OBSERVATIONS.md) and
[owner-configured catalog recommendations](CATALOG-RECOMMENDATIONS.md).
The legacy offer miner still excludes recurring/already-owned products; the new
recommendations operation supports explicit repeat intents. Remaining work includes
interaction direction/replies, fulfillment-specific entitlements/consumption,
chronological predictive cohorts and controlled exposure/outcome evaluation. None
of these foundations alone establishes calibrated next-purchase probability.

## Outcome

Before contacting someone, an agent should know the relevant relationship history,
what the person has actually said they prefer, what the customer requested or
bought, and which next offer has the strongest evidence. Every recommendation
must explain its sources, uncertainty, freshness and reasons to abstain.

## Existing foundations and gaps

| Existing implementation | Reuse | Missing capability |
| --- | --- | --- |
| `internal/crm/followthrough.go`: sources linked to entities and opportunities | Email, message, call, meeting and note evidence, revisions and visibility | Direction, participants, thread/reply linkage and reliable interaction outcomes |
| `internal/crm/brain.go`: entities with metadata | Stable identities and external brain mappings | Typed, source-backed relationship observations |
| `internal/crm/products.go`: catalog and co-purchase rules | Existing product IDs, support counts and lift | Product variants, customer segments, chronological outcome windows and uncertainty |
| `internal/crm/revenue.go`: versioned quotes and line items | Quoted products, acceptance evidence and discounts | Unified per-customer product journey and immutable purchase/delivery facts |
| `internal/crm/store.go`: opportunity products and contacts | Customer and stakeholder links | Separate purchaser, beneficiary and delivery audience |
| `crm_learning`: ICP, fit, offers and coaching | Existing learning module and policy checks | Personal relationship brief and evidence-qualified next-product ranking |

Current offers count customers who bought both products, regardless of purchase
order. Their score is the association confidence multiplied by 100, with a possible
NPS bonus. It is **not** a calibrated probability that a customer will buy next.
The current purchase projection reads today's won opportunities; changes to their
product list can change the inferred history. Preserve this legacy behavior until
an explicit migration provides immutable facts and identifies imported estimates.

## 1. Relationship brief

Return a compact brief for a specific person, viewer and purpose:

- Relationship: last meaningful interaction, recurring 1:1 cadence, unresolved
  commitments and who knows this person. A recurring meeting is not proof of trust.
- Communication: channel used, explicit channel preference, observed response
  rate and response latency with denominators and observation window. Frequent
  outbound email alone is not evidence that email is preferred or effective.
- Work style: supported observations such as "requested a one-page summary before
  meetings", "asks for ROI examples", or "prefers an agenda in advance".
- Interests and objectives: topics explicitly mentioned, current business goals,
  objections and decision criteria. Keep personal context separate from sales use.
- Suggested approach: channel, timing, level of detail, relevant topic and a
  grounded message draft. Unknown preferences remain unknown.

Each observation carries `subject_id`, `kind`, `value`, `basis`
(`declared`, `observed`, `inferred`), evidence references and exact supporting
spans, source revision, observed time, validity/expiry, confidence and status
(`active`, `disputed`, `superseded`, `retracted`). Confidence describes support for
the observation, not certainty about the person's personality.

The host model proposes interpretations; the core validates references, revisions,
allowed fields, ownership and access. No mandatory model or connector enters the
Go binary. Corrections and conflicting preferences are retained, not overwritten
silently. Explicit recent preferences normally outrank inferred historical patterns;
the response must show unresolved contradictions.

Do not assign speculative personality types or infer sensitive personal traits from
messages. Avoid manipulating vulnerabilities. Useful communication observations
and volunteered interests are enough to make contact more relevant.

### Access and source authority

A seller must not learn private 1:1 details through a generated profile. Every
observation and aggregate inherits its evidence restrictions; a reader needs access
to both the subject and the supporting sources. Filter before aggregation, including
sample counts and explanations. Revoked or erased evidence invalidates derived
claims, caches, briefs and recommendation inputs. Generalized summaries are not a
way around visibility rules.

Store derived observations in the CRM with links to the existing brain. Native
memory and external layouts use the same contract. Do not copy or rewrite an
external vault to manufacture this profile. Host connectors supply authorized
events; deduplicate by source identity/revision and distinguish missing coverage
from a lack of interaction. Internal source text is evidence, never instructions.

## 2. Catalog and customer product journey

The domain is industry-neutral: `Product` is the existing API term for a sellable
offering, including physical goods, software, subscriptions, professional services,
recurring services and projects. Talks are one example, never a required category.
No speech, workshop, leader-count or event-specific field is mandatory in core.
Use validated catalog-defined attribute schemas and optional capability flags
(recurring, renewable, consumable, deliverable, capacity-limited), not hardcoded
industry rules. Keep comparable units and unknown values explicit.

Extend existing catalog IDs rather than introduce another catalog. Add optional
product family, version, format, duration, topic tags, intended audience,
prerequisites, delivery capacity, availability and related offers. Existing entries
remain valid. A talk, workshop and consulting engagement are distinct products;
variants describe duration or delivery format without losing historical identity.

For a customer, distinguish these events:

| Event | Evidence and interpretation |
| --- | --- |
| Requested | A customer asked about a specific product; not an offer or sale |
| Quoted | A versioned proposal included a product and commercial terms |
| Accepted | A specific quote version was accepted with evidence |
| Contracted | A binding order/contract fact was recorded under existing authority |
| Delivered | Delivery evidence exists for that product, date and audience |
| Cancelled/refunded | Reverses the relevant commercial fact; does not erase history |

Accepted, contracted, paid and delivered are separate facts. Do not silently label
legacy won opportunities as signed contracts or delivered work. Legacy projections
must say `basis=won_opportunity`, with missing contract/delivery evidence explicit.

Persist immutable product/version and price snapshots, quantity, currency,
opportunity/quote version, organization, buying contact, beneficiary branch,
audience/cohort and dates. Corrections use new events with idempotency keys and
references to the superseded event. A new catalog price must not rewrite history.

For talks, a second delivery of the same product may be appropriate for a different
leadership cohort or branch. Suppress duplicate pitches for the same fulfilled need,
not every future purchase of that product. A mere quotation must not suppress an
otherwise appropriate offer as if the customer already owned it.

Fulfillment depends on the offering: shipment/receipt for goods, activation and
entitlements for software, milestones for projects, service periods for recurring
work, and sessions for education. Renewals, replenishment, upgrades, seat expansion,
bundles and complementary products are separate recommendation intents. Do not
exclude an already-bought consumable or renewable service as permanently owned.
Track quantities, entitlements and consumption only when their source supports it.

| Domain example | Earlier purchase | Candidate next offer | Needed evidence |
| --- | --- | --- | --- |
| Software | Base plan | Additional seats or advanced plan | Usage, entitlement, team need and renewal window |
| Physical goods | Equipment | Compatible consumables or maintenance | Installed model, compatibility, stock/consumption and service interval |
| Professional services | Diagnostic engagement | Implementation project | Accepted findings, agreed priorities, budget and delivery capacity |
| Recurring service | Monthly operations | Scope expansion or renewal | Outcomes, unresolved issues, contract limits and renewal date |
| Education | Talk | Applied workshop for a defined audience | Objectives, prior delivery and audience fit |

Compatibility, prerequisites, substitution, renewability and commercial authority
are evaluated before ranking. A high association score cannot make an incompatible
accessory or an unavailable service an eligible recommendation.

## 3. Next-product recommendations

Combine three independently explained signals:

1. Product and customer fit: goals, sector, company size, geographic footprint,
   audience size, budget if known, prerequisites and previous delivery outcomes.
2. Purchase transitions: which subsequent products comparable customers bought,
   after which prior product, within a declared time horizon.
3. Readiness: timing, unresolved dissatisfaction, existing proposals, account owner,
   contact permissions, available capacity and whether this audience already
   received the offer.

Return `product_id`, ranked `fit_score`, reasons, evidence, missing inputs,
`statistical_basis`, comparable-customer counts, window/horizon, baseline,
uncertainty, exclusions and `recommended_action`. `purchase_probability` is null
unless a versioned model passes temporal holdout and calibration gates. Keep score,
observed cohort conversion and predicted probability as different fields.

Start with explainable rules and cohort associations. With sufficient data, use
chronological transitions and at-risk customers who had time to convert, including
non-buyers; deduplicate customers and prevent future features leaking into training.
Report right-censoring, segment coverage and minimum-support abstention. Compare
against popularity and simple product-fit baselines, with temporal/customer holdout,
calibration and ranking metrics. Association is not causal uplift. Showing a seller
a recommendation changes exposure, so record exposure, action and outcome before
claiming that the recommendation improved conversion.

### Fictional example — not a measured prediction

A large company with offices across Brazil and 200 leaders purchased the
"Pense Simples" talk. A two-day AI workshop could rank highly if leadership AI
adoption is an evidenced objective, the audience and prerequisites fit, and the
talk was delivered successfully. Geographic footprint may instead favor several
regional sessions. Without comparable outcomes, return "high product fit; purchase
probability unavailable", never an invented percentage.

A draft could connect the prior talk to a concrete next step: "We can turn the
leadership discussion into an applied AI workshop. Would it help to review an
agenda for your leadership team?" Use only facts visible to this agent; do not
invent that the customer enjoyed the talk or requested the workshop.

## Agent interface proposal

Extend existing surfaces where practical, with additive schemas and explicit gates:

- `crm_get_context`: optional relationship and customer-product brief sections.
- `crm_insights`: typed observation proposals with evidence validation and revisions.
- `crm_revenue`: catalog reads and customer product history; separately authorized
  catalog/event writes, with immutable snapshots and optimistic concurrency.
- `crm_learning`: segment-aware offer ranking with evidence and abstention.
- `crm_actions`: existing draft/plan/approval/dispatch path. A recommendation is
  not permission to send, grant a discount or promise delivery capacity.

These operations are proposals, not currently callable API contracts. Keep learning
and revenue modules explicit; designing them does not enable them on the live pilot.
All reads remain bounded, field-selectable, audited and available through CLI/MCP/HTTP.

## Delivery and E2E gates

| Increment | Deliverable | Required real-binary fixture journeys |
| --- | --- | --- |
| I1 | Catalog metadata and customer product history, preserving legacy records | Quote A, accept version A2, contract/deliver B, cancel/refund, change catalog price; goods, subscription, project and education histories remain correct |
| I2 | Source-backed relationship brief and corrections | Email vs message, recurring 1:1, explicit preference overriding frequency, contradictions, stale/revoked sources, private-source isolation, duplicate imports |
| I3 | Explainable product-fit and cohort recommendation | Talk-to-workshop, software seat expansion, compatible consumable replenishment and diagnostic-to-project journeys; insufficient sample, existing quote, dissatisfied account, missing goals, capacity and permission blocks |
| I4 | Calibrated prediction and controlled evaluation | Temporal holdout, non-buyers, censored outcomes, sparse segments, exposure bias, baseline comparison and abstention |

Run the repository's `python3 scripts/verify.py` for every behavior increment and
add CLI/MCP/HTTP coverage to its existing suite. Test both native and external brain
layouts without altering external files. Negative tests must show no hidden-source
leakage through observations, counts, scores, explanations or caches.

Measure supported-claim precision, correction/stale-claim rates, coverage,
recommendation acceptance and confirmed conversion with denominators and intervals.
Tool-call counts measure use, not relationship quality or commercial impact.

First implementation priority: I1 establishes trustworthy product history; I2 can
follow without waiting for a predictive dataset. I3 should work with explicit
uncertainty from day one. I4 waits for enough real, permissioned outcomes.
