# Catalog fit recommendations

`crm_learning op=recommendations customer=<visible-entity-id>` evaluates explicit
owner-configured rules over visible, source-backed immutable paid events. This is
separate from `op=offers`, the [ordered first-purchase report](SALES-DECISIONS.md). Requires
learning, brain, source, opportunity and revenue read scopes. No sender is added.

Each catalog product may declare `available` (boolean), `capacity_units` (optional
nonnegative available units) and `recommendation_rules`:

```json
{
  "id": "compatible_supplies",
  "from_product": "equipment",
  "intent": "replenishment",
  "min_days": 30,
  "priority": 70,
  "required_attributes": {"profile_installed_model": "model-a"},
  "minimum_attributes": {"profile_operating_sites": 2}
}
```

Intents: complement, upgrade, renewal, replenishment and expansion. The latter
three allow the same product again. Complement and upgrade require a different
product and block already-purchased candidates. These are generic configuration
rules, not industry-specific fields. Attribute names and comparable numeric units
belong to the owner's catalog contract. Exact matches are case-sensitive; missing,
non-numeric and non-finite values remain unknown. Values come from the current
visible customer brain metadata, never from arbitrary caller-provided claims.

Paid facts must have remaining units after visible refunds. Superseded payments,
future events and obsolete evidence cannot seed recommendations. The latest
remaining purchase determines waiting time. A truncated commercial history causes
abstention before ranking. Hidden history is excluded and coverage remains unknown;
this is not a full entitlement, stock or accounting balance. Quotes, won deals and
contracts alone never prove payment. Partial refunds reduce units, not a calculated
financial LTV. A payment remains agent-reported, not provider-confirmed.

The response includes rule/product/intent, source event IDs, customer revision,
missing inputs, blocks, reasons and `fit_score` with
`score_basis=owner_configured_rule_priority`. Priority sorts rules; it does not
measure statistical confidence. `purchase_probability` is always null. There is
no comparable-customer model or causal claim in this operation.

Unknown product availability, zero capacity, unmet/missing attributes, waiting
periods, visible detractor feedback and open opportunities block review readiness.
Capacity is an owner declaration, not a reservation or a fulfillment guarantee.
`review_ready` only permits preparation for review; check consent, takeovers, contact
hours, approvals and dispatch policy using the existing contact/action tools before
outreach. Current availability and customer revision must be checked again before
promising terms. Never treat this read as authorization to send or spend.

At most 20 rules per product and 500 per catalog; at most 100 returned candidates
with explicit truncation. Ordering is deterministic. Reads retain audit, projection
and response budgets. No migration or external brain rewrite is necessary.

Validation: unit cases cover refund/correction exclusion, missing and invalid
attributes, timing, capacity, repeat intents, dissatisfaction and source visibility.
The existing full verification command exercises goods, software, projects and
education through CLI, MCP and HTTP, including scoped histories and compact reads.
Live conversion calibration, consumption, entitlements and controlled recommendation
exposure/outcome evaluation remain separate roadmap work.

## Native and external profile fields

External brain metadata is read through the existing mapping and projection, without
source writes. For native memory, the owner can add `profile_fields` to config.json,
for example `["profile_installed_model", "profile_operating_sites"]`. Agents with
existing brain write authority may then save those bounded string values through
`crm_save_entity` with normal revision checks. At most 30 unique `profile_` keys;
identity, access and built-in fields cannot be redefined. No new scope is granted.
Per-agent field projections can hide these attributes; hidden values produce missing
inputs, never matches, mismatch hints or implied eligibility. The host remains
responsible for the evidence supporting a stored profile value.
