# Reconciled CAC and empirically calibrated contribution forecasts

## Import contract

`crm_marketing op=economics_evidence key=... evidence=...` imports exactly one
`cac` close or `ltv` history. The envelope requires an opaque `source_ref` and
`revision`. Both are immutable: identical content replays; changed content under
the same source/revision conflicts even with a different command key. Corrections
use a new revision and return a new evidence ID. Reports explicitly select that
ID; versions are never automatically combined. Receipts contain IDs and timestamps,
not the potentially large input. Schema 16 stores the import in the CRM database.

Use the host agent's authorized accounting/analytics tools to obtain exports.
No provider credentials, automatic connectors or external writes are added to
CRM core. Imports contain expense references and aggregate customer cells only:
no names, email, CRM entity IDs, customer identifiers or source bodies. The host
must deduplicate customers before aggregation and keep independent source headers.
Do not manufacture controls by summing whichever rows arrived in a truncated export.

These operations reuse full-workspace economic access: analytics, marketing,
revenue, opportunities and brain read including confidential access; no team/own
visibility or brain projection. Writes also require marketing and revenue write.
Both modules must be enabled, and reports must be enabled for queries. Read,
write and retry checks apply every time. No new grants are silently added.

## Automatic CAC reconciliation

A `cac` close includes:

- `period_start` inclusive, `period_end` exclusive: closed UTC days, maximum 730.
- `currency`: one reporting currency for all amounts; no implicit FX conversion.
- `complete=true` and `first_ever_only=true`: exporter coverage assertions.
- `costs`: the itemized acquisition allocation contract from
  [UNIT-ECONOMICS.md](UNIT-ECONOMICS.md), including all seven categories and zeros.
- `category_totals_minor`: independent **gross** source totals for advertising,
  payroll, commissions, agencies, tools, events and other. Each must exactly equal
  its imported rows before acquisition allocation.
- `census_total`: independent source count of distinct first-ever acquired customers.
- `census`: exactly one `{day, customers}` row for every day, including explicit zero
  days. Daily counts must exactly match the control total. Renewals, reactivation
  and repeat purchases are excluded upstream.

The engine rejects incomplete day coverage, duplicate days/expense IDs, omitted
or null amounts, negative values, arithmetic overflow and control mismatches.
It automatically calculates allocated acquisition expense and CAC from the validated
import. Existing ad-spend rows are never added a second time.

Query `crm_reports kind=cac_reconciliation evidence_id=...`. Optionally provide
`snapshot_id` to compare a previously declared snapshot with the import. The
engine compares period, currency, acquired customer count and every expense ID,
category, amount and allocation. Differences are explicit and sorted; the old
snapshot remains unchanged. `imported_cac` always describes the import, not the
mismatching snapshot. A zero census produces null CAC, not zero acquisition cost.

`status=import_reconciled` means the imported detail matches the source control
headers and, when requested, the snapshot. It does **not** mean the external
provider independently confirmed the export or that fabricated source controls
could be detected. Exact internal reconciliation is separate from provider trust.
A snapshot mismatch returns `status=mismatch` with actionable difference codes.

## Contribution LTV forecasting

An `ltv` import fixes the target population (`population_ref`), currency and
`horizon_days` (1..730). The outcome is net contribution over exactly that horizon,
including refunds and delivery/service costs but excluding acquisition expense.
It is an undiscounted finite-horizon estimate, with no terminal lifetime extrapolation.
The same contract applies to goods, services, subscriptions and projects.

Required source assertions: `complete`, `disjoint_customers`,
`feature_known_at_acquisition`. The last assertion prevents using future purchase
values as an acquisition-time predictor. `customer_total` is an independent source
control; all cell counts, including immature customers, must match it.

Each aggregate cell contains `acquired_on`, `initial_value_minor`,
`contribution_minor`, and `customers`. It represents distinct customers sharing
those values; it must not be a rounded bin of different outcomes. Duplicate cells
must be consolidated upstream. Counts are positive. Initial value is nonnegative;
contribution may be zero or negative. Both amounts are bounded to 1e12 minor units
in absolute value. At most 1,000 cells and 1,000,000 customers are accepted.

`observed_through` is an exclusive UTC cutoff no later than today. Mature cells
require a contribution; cells whose horizon has not elapsed require null. Missing
mature labels are rejected rather than silently removed. No identity-level data
is stored. Use a cohort/population whose complete outcomes and independent customer
counts can actually be exported; otherwise keep the assumption scenario endpoint.

### Frozen chronological evaluation

The source fixes `train_before < calibrate_before < observed_through` before using
holdout results to assess the model. Do not tune cutoff dates or populations by
repeatedly inspecting test results. Model IDs bind the evidence revision and
algorithm version; future import revisions are new evaluations. Change the
algorithm version whenever fitting rules, interval construction or publication
gates change; do not reuse a model ID for a different method.

- Training: outcomes fully mature by `train_before`.
- Calibration: acquired on/after `train_before`, fully mature by `calibrate_before`.
- Test: acquired on/after `calibrate_before`, fully mature by the observation cutoff.
- Immature customers and cohorts crossing the training/calibration maturity
  boundaries are reported separately and never leak into an earlier fold.

`temporal_linear_contribution_v1` fits a weighted linear regression of horizon
contribution on acquisition-time initial value using training cells only. Weights
are exact customer counts. A constant training population falls back to its mean.
The baseline is the training population mean, without the initial-value feature.
There is no refit on calibration or test labels and no external model call.

Absolute calibration residuals determine a symmetric interval using the ranked
90% finite-sample quantile `ceil((n_calibration + 1) * 0.9)`. This follows the
split-calibration construction described by
[Angelopoulos and Bates](https://arxiv.org/abs/2107.07511). Exchangeability is not
assumed for chronological commercial data: coverage here is an empirical holdout
measurement, not an unconditional future coverage guarantee under distribution shift.

### Publication gates

`crm_reports kind=ltv_forecast evidence_id=... initial_value_minor=...` publishes
`value_minor`, `lower_minor` and `upper_minor` only when all fixed v1 gates pass:

- At least 30 training, 20 calibration and 20 test customers.
- Evidence observation cutoff is no more than 90 days old.
- Test mean absolute error is no worse than the training-mean baseline.
- Test interval coverage is at least 90%, and its 95% Wilson lower bound is >=70%.
- Absolute test aggregate bias / max(1, mean absolute contribution) is <=10%.
- The queried initial value lies inside each fold's observed initial-value range.
- Numerical results stay within the supported range.

These are conservative implementation gates, not universal scientific thresholds.
The Wilson bound is a descriptive binomial diagnostic; correlated customer
outcomes can invalidate an independence-based confidence interpretation.
The result exposes sample counts, excluded/censored counts, MAE, baseline MAE,
coverage, its lower bound, bias, population, currency, horizon and model version.
Passing status is `calibrated_holdout`; failure returns null prediction with
`insufficient_data`, `stale_evidence`, `calibration_failed`,
`outside_feature_support` or `numeric_range_exceeded`. Metrics remain diagnostic
when available. Intervals can include losses; no artificial zero floor is imposed.

A prediction is for a new customer at acquisition in the imported population,
not remaining value of an existing customer, a probability of purchase, a causal
uplift or permission to spend/contact. Reevaluate on fresh outcomes; monitor cohort
mix and drift. Do not compare this undiscounted horizon estimate to a differently
defined scenario or CAC cohort without reconciling the definitions.

## Validation and remaining work

`python3 scripts/verify.py` reuses the real-binary revenue/marketing journey across
CLI, MCP and HTTP. It covers controls, revision conflicts, automatic comparisons,
calibrated predictions, drift abstention and access revocation. Domain regressions
cover missing outcomes, censoring, temporal boundaries, sample gates and stale data.
All fixtures are synthetic, not production calibration evidence.

Next: provider-signed/retrieved control manifests, automated identity-safe customer
census exports, immutable payment/refund ingestion, broader feature models,
pre-registered rolling evaluations and live drift monitoring. No installed GrokBot
runtime, financial system or second-brain content is changed by these commits.

## Reconcile a closed acquisition cohort with realized contribution

Use the same unrestricted economics permissions as CAC reconciliation.
Supply an independent accounting control inside the CAC evidence, alongside
the existing cost controls and daily census. Use a new immutable revision
when adding controls to a prior import. For example, a January cohort of
two first-ever customers with contributions of 4000 and -500 minor units
would match this separately exported control.

```json
{"cohort_control":{"population_ref":"first-buyers-v1","ledger_ref":"close-jan-30d","horizon_days":30,"contribution_minor":3500}}
```

The control covers the same acquisition period and reporting currency as the
CAC close. Use contribution through each customer's exact horizon, including
refunds and delivery costs but excluding acquisition costs. Do not derive the
control from the LTV cells being checked. A zero control requires evidence.

Import the LTV history separately under the same population definition. Call
`crm_reports` with the returned evidence IDs.

```json
{"kind":"cohort_reconciliation","evidence_id":"CAC_IMPORT_ID","evaluation_evidence_id":"LTV_IMPORT_ID"}
```

The report selects acquisitions in the half-open UTC close period and compares
the customer count for every day, including zeros. It requires a matching
currency, horizon and population, a complete observation period, no censored
customers and an exact weighted contribution total. A mismatch returns
`status=withheld`, a sorted list of differences and null per-customer metrics.
Check the contributing source revision before issuing any correction.

On a match, `horizon_ltv_minor` is realized contribution per acquired customer
through the fixed horizon. With 2000 allocated acquisition cost in the example,
CAC is 1000, horizon LTV is 1750 and net is 750 in minor units per customer.
This is an aggregate reconciliation. It cannot prove identity-level membership,
independence of the accounting export, causal attribution or future LTV.
