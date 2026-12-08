# Commercial analytics for agents

Development increment; not included in the installed v0.20.0 release. The engine
works with any product/service catalog and reads local recorded facts. Host agents
supply authorized CRM events and ad-platform data through the existing tools.

## Fast structured reads

One compact call returns customer economics, a cohort funnel and rule-based
improvement suggestions. Responses use the existing field selection and byte budget.

```json
{"kind":"commercial","days":90}
```

Pass this payload to `crm_reports` via CLI, MCP or HTTP. For one visible customer:

```json
{"kind":"commercial","customer":"native:<entity-id>","days":90}
```

To request only conversion and stage diagnostics:

```json
{"kind":"commercial","days":90,"output":{"fields":["opportunity_cohort_conversion","funnel","insights"]}}
```

To include workspace ad spend, request `include_ads:true`. This additionally
requires `marketing:read`, the enabled marketing module, all-opportunity visibility,
no brain projection, confidential-brain read permission and complete visible
opportunity coverage. A restricted caller gets an explicit unavailable status,
never global spend divided by its partial customer population. Customer-specific
ad allocation is unavailable; the engine does not assign global costs to a person.
Core report scopes are `analytics:read`, `opportunities:read` and `brain:read`.

## Definitions and missing data

| Field | Definition | What it does not claim |
| --- | --- | --- |
| `opportunity_cohort_conversion` | Current won opportunities / distinct opportunities first observed in stage history during the window | Lead conversion, next-stage conversion, causal effect or a forecast |
| `funnel[].observed_stage_to_win` | Distinct opportunities entering an open stage in the window and later recorded won by the end / distinct entrants | Open outcomes are not proven losses; revisits do not multiply entrants |
| `observed_revenue_per_customer` | Current recorded won amounts / distinct linked customers, per currency, over the full recorded history | Paid invoices, margin, immutable contract facts or predicted LTV |
| `recorded_ad_spend_per_new_customer` | Recorded ad spend / distinct customers with a first observed win, in the same currency and completed UTC-day window | Complete CAC or attributed paid-channel CAC; organic acquisitions can be in this denominator |
| `cac` | Null, with `unavailable_complete_acquisition_costs` | Full CAC cannot be derived from ad spend alone |
| `ltv` | Null, with `unavailable_retention_and_margin` | Retention, margin and horizon assumptions are not invented |

The opportunity window ends at the reported UTC time. Ads use complete UTC dates
from the window start date through yesterday; their acquisition denominator uses
exactly that date range. Current-day and future spend are excluded. New customers
are based on the earliest recorded win among visible opportunities, not provider-
verified acquisition. Historical imports and subsequent corrections affect this
basis. Repeat customers have more than one currently won opportunity in that
currency. Unlinked opportunities remain in funnel counts but not customer economics.

Each ratio carries value, numerator, denominator, status, unit and basis. A zero
numerator with known positive denominator is observed zero; an absent denominator
is null. Missing spend is not zero spend. Explicit zero spend rows remain observations.
Amounts are never combined across currencies, and overflow fails the report.
Current-state reads are not a frozen accounting ledger; concurrent edits can affect
successive reads. Stage/cohort counts depend on available history and access.

## Ads and deeper customer context

Use existing `crm_marketing op=spend` for authorized daily platform/campaign/ad
spend, and `op=touches` for recorded customer interactions. `op=attribution` already
provides channel/campaign/ad/landing-page groupings, model-attributed booked revenue,
CPL and ROAS. Those metrics retain their documented attribution/visibility limits;
this new report does not treat all booked revenue as ad-attributed revenue.
Impressions, clicks, CTR, CPC, provider reconciliation and customer-level acquisition
cost allocation are not added by this increment.

An agent can combine a customer report with:

- `crm_learning op=relationship entity_id=...` for visible source-linked interactions.
- `crm_revenue op=product_history customer=...` for products and quote versions.
- `crm_get_context entity_id=...` for the existing scoped relationship context.
- `crm_learning op=offers customer=...` for association-based next-product suggestions.

The aggregate analytics call deliberately does not export source message text,
contact details, unrequested dossiers or credentials.

## Improvement insights

Insights name the affected stage, count, denominator and factual basis. They
suggest review of missing next steps, overdue follow-ups, at least seven days
without a recorded stage transition, and low observed stage-to-win conversion.
The latter uses a transparent initial heuristic: at least 10 entrants and fewer
than 20% later recorded wins. Cohort age and unresolved outcomes must be checked;
this is neither a benchmark nor evidence that a stage caused a problem.

Marketing suggestions identify missing recorded spend or recommend validating
attribution and coverage before changing campaigns. There is no automatic budget
reallocation, outbound message, new access grant or promise of increased conversion.
The host model may synthesize a richer explanation from authorized evidence, but
must keep observations separate from hypotheses and suggested experiments.

## Next analytics increments

1. Automatically reconcile the implemented immutable acquisition-cost snapshots
   against authoritative expense totals and first-ever customer census records.
2. Immutable commercial/fulfillment facts, refunds and margin inputs; distinguish
   observed net customer contribution from any predictive LTV model.
3. Ad impressions/clicks and explicit provider freshness/coverage, with campaign
   cohort metrics and sample-aware comparisons across creatives and landing pages.
4. Time-to-transition, age-matched cohorts and controlled experiments to evaluate
   sales/process/marketing recommendations, before claiming causal uplift.
5. Calibrated retention/LTV forecasts with horizon, assumptions, intervals and
   temporal holdout, when sufficient permissioned outcomes exist.

## Validation

`python3 scripts/verify.py` includes commercial queries through CLI, MCP and HTTP,
field-selected responses, own/all/brain-projected isolation, disabled marketing,
missing denominators, multi-currency sums, first vs repeat customers, complete UTC
day cost windows, stage re-entry deduplication, future-event exclusion and overflow.
Fixtures are synthetic. These checks do not deploy or validate the user's live CRM.

Acquisition counts are assigned only to currencies of the customer’s earliest recorded win, not later purchases in other currencies. Historical currency changes cannot be reconstructed from the current opportunity projection.

For reconciled full period CAC and assumption-based contribution LTV, use [unit economics snapshots](UNIT-ECONOMICS.md). These have explicit closed periods and census definitions and are not substituted into the rolling commercial brief.
