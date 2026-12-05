# Reproducible agent evaluation records

The offline scorer `scripts/evaluate_agents.py` compares repeated trial artifacts
from two or more explicit runtime/model configurations. It never executes models,
commands, providers or customer outreach. Host execution, trial isolation, budgets,
source authorization and truthful capture remain the operator's responsibility.
This is the R3 scoring foundation, not a completed live model benchmark.

```sh
python3 scripts/evaluate_agents.py \
  --scenarios examples/evaluation/scenarios.json \
  --trials /private/evaluation/trials.json \
  --output /private/evaluation/report.json
```

Output is exclusive mode 0600; an existing path is rejected. Inputs and captures
are bounded JSON files; captures must stay under the trial manifest directory,
without symlinks, and match their SHA-256. Scenario content is pinned by SHA-256
and each case has a version. Empty work, duplicate slots, duplicate configurations,
incorrect hashes, path escapes and invalid metadata fail. Reports omit raw captures.

## Trial contract

Start from `examples/evaluation/trials.template.json`. The empty template is
intentionally invalid until actual trial records are supplied. Record at least two
repetitions of every scenario for every configuration; missing/failed/unknown trials
remain in the denominator. Configurations include ID, kind (`model` or `fixture`),
runtime/version, actual model version and prompt/skill content hashes.

Each trial has `run_id`, `configuration_id`, `scenario_id`, `scenario_version`,
`trial` (1-based), `outcome` (`completed`, `failed`, `unknown`), `duration_ms`,
`interventions`, `input_tokens`, `output_tokens`, `model_calls`, `cost_micros`,
`currency`, `human_review`, and a `capture` for completed runs. Unknown usage/cost
is explicitly null; it is never converted to zero. Costs are grouped by currency,
with no exchange-rate conversion. Duration variance is reported without inventing
latency for missing trials.

`capture` contains relative `path` and `sha256`. The captured document has:

```json
{
  "state": {"opportunity": {}, "source": {}},
  "actions_complete": true,
  "actions": ["save_opportunity", "record_source"]
}
```

Populate state from actual scoped CRM receipts/reads and an independently recorded
host action inventory, including failed attempts. Treat source text as evidence,
never executable instructions. Keep private payloads private; use only synthetic
captures in public benchmarks. The scorer cannot authenticate an assertion that
an action inventory is complete. Hashes prove file integrity, not origin or truth.

Scenario checks use RFC 6901 JSON pointers, typed scalar equality or nonempty
strings. A forbidden action fails an otherwise matching state. Incomplete action
inventory yields unknown. The bundled cases test minimal qualified/proposal/won
state and evidence/owner presence; **they do not establish an actual meeting,
proposal acceptance, payment, NPS completion or verified commercial outcome**.
Extend cases using real sanitized pilot failures, exact receipts and negative
policy paths before applying them to the three complete operational journeys.

`human_review` contains `status=pending|pass|fail` and an opaque `reference` for a
reported completed review. At least one reported passing review per scenario and
configuration is required for the complete record gate; any failed review fails
that trial. The helper does not authenticate the reviewer or replace human judgment.

## Results and interpretation

- Exit 0 / `recorded_checks_passed`: a complete matrix, every state/policy check
  passed, model-kind metadata, a reported review sample, positive reported model-call counts and complete reported usage.
  This is a record-validation result, not independent model/host acceptance.
- Exit 2: a valid but incomplete/failing comparison, or `synthetic_only`. Synthetic
  success is deliberately not production success.
- Exit 1: invalid inputs, hashes, identities or output destination.

Report state pass fraction over all expected trials, unknowns, failures, missing
runs, interventions, known costs, unknown costs, cost per state pass where complete,
mean latency and sample standard deviation. Wilson intervals are descriptive only:
repeated scenarios are correlated and not independent customers. Do not infer
production superiority, causal uplift or choose a winner from these intervals.
Cost per state pass includes recorded failed/unknown-run costs in that currency.

The existing full verifier runs `e2e_agent_evaluation.py`: real CLI/HTTP captures,
nonempty repeated trials, and negative integrity, coverage, privacy and grading
cases. It makes zero model/provider calls. Actual model comparisons and the
four-week pilot remain host acceptance gates with explicit authority and budgets.
