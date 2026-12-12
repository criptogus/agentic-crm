# Private strategy and pilot review

Run from a trusted checkout. Keep manifests and outputs outside Git. Each output
is a new private file. The helper neither sends messages nor changes a strategy.

## Operational evidence

Run `python3 scripts/strategy_review.py pilot INPUT.json OUTPUT.json` on a
[bounded pilot manifest](OPERATIONAL-PILOT.md). It revalidates the original
capture hashes and [four weekly manifests](OPERATIONAL-PILOT.md#closing-reconciliation), then requires 28 closed UTC days, at least one due
commitment per week and evidence for all three journeys. Short reports can still
be reviewed with pilot_report.py. A passing result only qualifies for human
review. Independently check the provider, incidents and operator evidence.

## Temporal and margin comparison

Run `python3 scripts/strategy_review.py experiment INPUT.json OUTPUT.json`.
Example input shape with one synthetic row (insufficient for scoring):

```json
{
  "kind":"fixture","cutoff":"2025-01-01","end":"2025-10-01",
  "as_of":"2025-10-02T00:00:00Z","currency":"USD",
  "strategy":"expansion-v3","control":"expansion-v2",
  "randomized":true,"census_complete":true,
  "rows":[{"customer_ref":"synthetic-1","segment":"midmarket",
    "assigned":"2025-01-01","arm":"expansion-v3","currency":"USD",
    "converted":true,"net_margin_minor":4200}]
}
```

Use host_reported only for actual captures. Use a single product, acquisition
population and reporting currency. Freeze segment and assignment before exposure.
Supply every assigned customer once, including nonconverters. Use a consistent
90-day conversion definition and net margin including delivery, discount and
execution costs, including losses. Use null for unresolved outcomes. Host
attestations about randomization and complete coverage require independent review.

The training window ends at cutoff. Holdout assignments start on or after cutoff.
The end is exclusive. Remove immature and straddling windows. Compare the Brier
score of training segment frequencies with the global training rate over the
same scored observations. Lower is better. Require 30 mature training customers
per segment and 30 scored holdout customers. For margin, compare mean treatment
minus control across all mature holdout assignments, with at least 30 per arm.
The approximate normal interval assumes independent customers and is sensitive
to outliers. Review sparse segments and assignment balance separately. Conflicts
must be resolved or supplied as unknown. Incomplete census or missing mature
outcomes suppresses comparison. These checks cannot establish causal impact.

Exit 0 indicates complete host-reported review inputs, 2 indicates synthetic or
insufficient evidence, and 1 indicates invalid data or output. No exit code is
approval to activate a strategy. Keep the prior strategy version and revert
through the host's existing change process if adverse outcomes emerge.

## Versioned review and rollback target

Use the planned mode for a fixed holdout with known participants. Before
assignment, store an immutable copy of the plan and its exact SHA-256 in the
owner's private change record. Do not publish customer references. The
following abbreviated shape illustrates one assignment. A review requires
at least 30 customers per arm and sufficient historical support.

```json
{
  "schema_version":1,"experiment_id":"exp-42","revision":"r1",
  "registered_at":"2024-12-30T12:00:00Z",
  "cutoff":"2025-01-01","end":"2025-10-01","currency":"USD",
  "strategy":"expansion-v3","control":"expansion-v2",
  "minimum_per_arm":30,"loss_limit_minor":200,"minimum_gain_minor":300,
  "assignments":[{"customer_ref":"synthetic-1","segment":"midmarket",
    "assigned":"2025-01-01","arm":"expansion-v3"}]
}
```

Include all holdout assignments exactly once, each with 90 days to mature by
the exclusive end. Do not include training customers in the plan. Use the
original assignment for every participant regardless of actual exposure.
Keep complete training and holdout rows in the experiment input. Add the
original digest as its `plan_sha256` field. Verify against the owner's
independent record before interpreting the result. A local digest binds
files together but cannot prove the registration date or randomization.

```sh
python3 scripts/strategy_review.py experiment INPUT.json OUTPUT.json --plan PLAN.json
```

The tool rejects a missing or changed plan, late registration, invalid
thresholds and mismatches in version, period or currency. Missing or changed
assignments, inadequate sample size, unscored segments, unknown outcomes,
zero-width intervals or absent census or randomization attestations withhold
the margin comparison. Inspect `strategy_review.gaps` before making a decision.

Use one predeclared review at the closed endpoint. Limits apply to the mean
net margin difference per assigned customer in minor currency units. An
upper interval endpoint strictly below the negative loss limit gives
`review_rollback` with the exact control version as `rollback_target`.
A lower endpoint strictly above the gain threshold gives `review_gain`.
Overlap or equality is inconclusive. These approximate intervals do not
adjust for repeated looks, clustering or multiple experiments.

For a rollback review, compare the digest, version currently deployed,
original control artifact, eligibility and assignment logs. Preserve all
outcomes. Obtain the existing owner's change approval before reverting.
Record the actual version and post-change checks separately. The helper
cannot revert or activate anything. Fixtures always exit 2 and the
unplanned comparison never emits a rollback recommendation.

## Evaluating a frozen forecast

The optional `forecast` object in PLAN.json evaluates actual predictions
alongside the reconstructed segment comparison. Record it and each assignment's
integer `probability_bps` (0 through 10000) before freezing the plan. Predict
conversion within 90 days under the assigned arm. Use the same definition for
a disjoint historical baseline of at least 30 mature customers. Example object:

```json
{
  "model_version":"renewal-v3",
  "baseline_snapshot_ref":"snapshot-1",
  "baseline_as_of":"2024-11-01T00:00:00Z",
  "baseline_customers":100,
  "baseline_conversions":35
}
```

Verify the baseline census, timestamps and model inputs against the independent
registration record. Reject overlap and any use of future outcomes. The
aggregate snapshot alone cannot prove those conditions. Keep these references
private. Supply `execution_cost_minor` for every holdout row in INPUT.json,
including explicit zeroes. Include those costs once in net margin. This report
does not subtract them again. Missing costs suppress totals and mark a gap.

Use the same experiment command with --plan. Inspect `frozen_forecast` separately
from margin review. Incomplete assignments, insufficient arm counts, unresolved
outcomes or missing design attestations suppress the forecast scores. Forecasts
already frozen for every customer can still be scored when a retrospective
segment is sparse or margins are constant.

Negative paired Brier differences favor the model. The conservative two-sided
95% Hoeffding interval assumes independent customers and a single fixed review.
An interval spanning zero is inconclusive. Calibration compares mean predicted
and observed conversion within five 20-point probability bands. Lower bounds
are inclusive and only the last band includes its upper bound. Bands below 30
show counts only. Wilson intervals describe observed rates in individual bands.
Predictive accuracy does not establish incremental sales or justify rollout.
