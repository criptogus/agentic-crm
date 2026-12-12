# Private strategy and pilot review

Run from a trusted checkout. Keep manifests and outputs outside Git. Each output
is a new private file. The helper neither sends messages nor changes a strategy.

## Operational evidence

Run `python3 scripts/strategy_review.py pilot INPUT.json OUTPUT.json` on a
[bounded pilot manifest](OPERATIONAL-PILOT.md). It revalidates the original
capture hashes and census, then requires 28 closed UTC days, at least one due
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
