# Acquisition cost and lifetime contribution

Agents can persist an immutable period-close snapshot with
`crm_marketing op=economics_snapshot` and retrieve it with
`crm_reports kind=unit_economics snapshot_id=...`. This works through CLI,
stdio MCP and HTTP for any product or service. No provider connector or
subscription billing model is required. Both marketing and revenue modules must
be enabled; reports must also be enabled for retrieval.

## Complete period CAC

CAC is acquisition-allocated sales and marketing expense divided by the
first-ever acquired customer census for the same closed UTC period. It is a
**period blended CAC**, not causal campaign attribution or a lag-adjusted cohort
estimate. Renewals, repeat purchases and reactivations do not count as acquisitions.
An agent must reconcile its census with the authoritative sales/accounting records;
this census is supplied explicitly, not inferred from mutable won opportunities.

Each cost row needs a unique ledger ID, an opaque evidence reference, an amount
in minor currency units and an explicit acquisition allocation in basis points.
The seven categories are advertising, payroll, commissions, agencies, tools,
events and other. Every category must appear, with a zero row if it had no cost.
Allocate shared sales/marketing expenses explicitly; the excluded share belongs
to retention, expansion or another activity. Each allocated row is rounded down
to a minor unit before summing. Negative expense and overflow are rejected;
reconcile credits against the expense before submitting a net nonnegative row.

`coverage_complete=true` attests completeness, deduplication and reconciliation.
A reconciliation reference and a census reference are required. This is a caller
assertion: the CRM validates structure and arithmetic, **not the external books**.
Successful CAC has status `declared_complete`. Zero acquisitions yield null with
`insufficient_data`; an explicitly zero expense with acquisitions yields zero.
Missing fields cannot silently become zero acquisitions or zero LTV assumptions.

One reporting currency covers the entire snapshot. Convert source currencies
outside the CRM using an explicitly documented rate/date policy in the accounting
reconciliation. Never put unconverted multi-currency amounts into one snapshot.
Existing `ad_spend` rows are **not** added automatically: include reconciled ad
expense once in the cost ledger to avoid counting it twice. Duplicate IDs within a
snapshot are rejected; duplicate economic expenses under different IDs require
external reconciliation and cannot be detected reliably by this calculator.

## LTV scenario

Optional `ltv` assumptions specify revenue per customer per period, contribution
margin after delivery/service costs, retention, discount rate, period length and
horizon. All rates use basis points and the same period. The population must match
the acquisition census if comparing LTV to CAC. Use an opaque evidence reference
to document the population and why the assumptions apply.

For periods `t = 0 ... horizon_periods - 1`:

```
LTV = sum(revenue_per_customer_period * contribution_margin
          * retention^t / (1 + discount)^t)
```

The first period occurs at t=0; there is no terminal value. The horizon is capped
at 120 months. For services and one-off goods, retention means a constant
repeat-business survival assumption; use one period when repeat purchases are not
supported. This is an **assumption scenario**, not a calibrated prediction,
observed lifetime revenue, probability to buy a product or a guarantee of profit.
No uncertainty interval is invented. LTV/CAC is null when CAC is absent or zero.
Acquisition cost is excluded from contribution margin to avoid double counting.

## Example

Submit the following `economics` payload with a stable `key` and
`op="economics_snapshot"` to `crm_marketing`:

```json
{
  "period_start": "2026-01-01",
  "period_end": "2026-02-01",
  "currency": "USD",
  "coverage_complete": true,
  "acquired_customers": 2,
  "census_ref": "synthetic-census-jan",
  "reconciliation_ref": "synthetic-close-jan",
  "costs": [
    {"id":"ads","category":"advertising","amount_minor":1000,"acquisition_bps":10000,"evidence_ref":"ledger-ads"},
    {"id":"pay","category":"payroll","amount_minor":2000,"acquisition_bps":5000,"evidence_ref":"ledger-pay"},
    {"id":"commission","category":"commissions","amount_minor":0,"acquisition_bps":10000,"evidence_ref":"ledger-commission"},
    {"id":"agency","category":"agencies","amount_minor":0,"acquisition_bps":10000,"evidence_ref":"ledger-agency"},
    {"id":"tools","category":"tools","amount_minor":0,"acquisition_bps":10000,"evidence_ref":"ledger-tools"},
    {"id":"events","category":"events","amount_minor":0,"acquisition_bps":10000,"evidence_ref":"ledger-events"},
    {"id":"other","category":"other","amount_minor":0,"acquisition_bps":10000,"evidence_ref":"ledger-other"}
  ],
  "ltv": {
    "revenue_per_customer_period_minor":10000,
    "contribution_margin_bps":5000,
    "retention_bps":5000,
    "discount_bps":0,
    "period_months":1,
    "horizon_periods":3,
    "evidence_ref":"synthetic-repeat-business-model"
  }
}
```

Allocated cost is 2000 minor units; CAC is 1000; LTV is 8750; LTV/CAC is 8.75.
The example is synthetic. It does not authorize budget or customer contact actions.

## Authority, provenance and corrections

Read access requires analytics, marketing, revenue, opportunity and brain read,
including confidential brain access, and unrestricted workspace visibility with no
brain projection. Write additionally requires marketing and revenue write. No
role gets new confidential access automatically. Policy is checked again on
retry and retrieval, including after scope revocation. Snapshots are workspace
financial aggregates and are not made available to partial/team views.

Snapshots contain the full input, calculation, creation actor/time and a
content-derived ID. Command keys provide idempotent retries; identical input with
a new key returns the same snapshot. Corrections name `supersedes` and preserve
currency and period. Historical snapshots remain unchanged. Explicitly choose
the snapshot to report: branches/corrections are not auto-selected or summed.
Cost/reference IDs must be opaque and contain no personal data, source body,
secret, credential or sensitive URL. The aggregate ledger does not attach source
records or expose customer lists. Schema 15 stores it in the CRM database and
includes it in encrypted database backups.

The commercial brief retains its conservative CAC/LTV nulls because its rolling
window and mutable opportunity population are different from a reconciled close.
Use the explicit snapshot endpoint for these metrics; do not silently blend them.
Next: provider-confirmed census retrieval, immutable payments/refunds and margin
facts, broader cohort models, and validated attribution.

For automatic reconciliation to imported source controls and empirically calibrated forecasts, see [RECONCILIATION-AND-LTV-FORECAST.md](RECONCILIATION-AND-LTV-FORECAST.md). The original declared snapshot and scenario contracts remain unchanged.
