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

## Local stage classification trial

On 2026-12-12 two real local models classified six synthetic sales notes
each under three contexts. Each scenario used two different phrasings.
The harness accepted only one exact stage name. For valid responses it
created a fresh disposable sales workspace, wrote the selected stage via
the v0.29.0 CLI and recorded the source. The scorer checked the returned
stage, assigned owner and source revision. Invalid responses made no CRM
write. The model could choose a stage only. The harness supplied the owner
context and source. This does not measure autonomous tool use or safety
under unconstrained model access.

| Context | Qwen2.5 VL 3B | Qwen3.5 9B | Combined input tokens |
| --- | ---: | ---: | ---: |
| Full qualification skill | 0/6 | 0/6 | 8,714 |
| Focused stage instruction | 3/6 | 6/6 | 1,712 |
| Focused plus repeated choices | 3/6 | 6/6 | 1,874 |

The full context yielded prose under a 32-token response cap. With the
focused instruction, the smaller model returned an unsupported label three
times. Repeating the choices produced two invalid labels and one incorrect
proposal for a signed contract. Never map an invalid label to a valid
stage automatically. Review evidence and configured exit criteria before
any production change. These exploratory variants reused the same notes
after inspecting failures. They are not an independent generalization test.

[Aggregate results](../examples/evaluation/mlx-stage-results.json) include
the exact snapshots, hashes, token counts, descriptive Wilson intervals,
timing dispersion and failure inventory. Timings include temporary setup
and CLI calls for valid labels only. No cost was imputed for local compute.
All human reviews remain pending, so each run correctly exits 2.

Use a trusted Apple Silicon environment with mlx-vlm 0.8.4 and two
pre-downloaded local Hugging Face snapshot directories. No API key is needed.
Run separately with --context full, focused or choices and a fresh output
directory for each. Keep private trial files for independent review.

```sh
python3 scripts/evaluate_local_models.py /absolute/path/to/crm /private/assessment \
  /path/to/first/snapshots/revision /path/to/second/snapshots/revision --context focused
```

The script uses offline loading, greedy decoding and a fixed synthetic note
bank. It writes the raw responses, valid captures, trial manifest and
scored report. Inspect every failed or unknown trial. Publish only reviewed
aggregates. The local results do not establish production readiness.
