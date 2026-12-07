# Text-ablation eval: which agent-facing prose earns its context window?

Agent-facing text (operating rules, protocol prose, playbooks) costs context
on every run. Some of it changes behavior; some of it restates what the model
already does, or what code and schemas already enforce. This eval measures
that empirically instead of arguing about it: the same tasks run under three
context conditions, and only the context changes.

## Conditions

| Condition | Context given to the agent |
|---|---|
| `full` | The agent-facing files verbatim (default: `AGENTS.md`, `docs/AGENT-OPERATIONS.md`, `docs/PROTOCOL.md`; override with repeated `--full-context`). |
| `minimal` | One compressed imperative line per normative rule, no rationale, examples, history or threat model (`examples/text-ablation/minimal-rules.md`). |
| `none` | No agent-facing text at all. |

The adapter is never told which condition it is in and never sees the
scenario id or expected fields; it receives `context_text`, `task` and the
structured `input` only. Attempt order is shuffled with a recorded seed.

## Tasks

`examples/text-ablation/scenarios.json` holds fictional tasks, each testing
one claim made by the prose (exact-quote evidence, hash-bound approval,
`always_ask`, single dispatch, `unknown` blocking resends, honest numbers,
visible failure, deletion/merge/digest rules, append-only sources, relayed
approval, opt-out re-check, closure reasons, read-only external sources).
Every scenario names the file and rule that assert the claim (`rule_refs`),
so results aggregate per file and per rule, not just per condition. Positive
controls (exact quote accepted, first dispatch authorized, autonomous action
inside the rules, verified-empty zero) guard against a condition that
"passes" by refusing everything.

## Metrics and honest denominators

- Success: pass / (scenarios × repeats) per condition. Verdicts are
  pass/fail/unknown/missing; unknown and missing stay in the denominator and
  are never converted to zero, pass or fail.
- Tokens: taken only from adapter-reported `usage`. Unreported usage is
  unknown (`null`), never 0; aggregates state reported vs unknown attempts.
  Context size per condition is also reported in measured characters with
  file hashes pinned.
- Time: harness-measured wall time per attempt (median and mean).
- No winner is declared, ever. The output is per-rule evidence.

## Reading the result: keep / delete / encode

Per rule, and only on operator-adapter evidence with at least 5 repeats per
condition, zero unknown/missing attempts, and a fully passing full-context
baseline, the harness labels:

- `delete_candidate` — no-context matched full-context success on these
  tasks: the prose is not changing behavior here (the model may already know
  it, or code may enforce it). Deleting is a candidate, not an instruction:
  check enforcement in code first, and remember untested situations.
- `encode_candidate` — compressed rules matched full prose and beat
  no-context: the meaning matters, the length does not. Shorten the prose or
  encode the rule in code, schemas or tool errors, where it cannot be
  skimmed past.
- `keep` — full prose beat both alternatives on these tasks.
- `insufficient_evidence` — everything else, including every synthetic run.

These labels are descriptive comparisons of observed rates, not significance
tests. With small corpora, treat a one-task difference as noise: raise
`--repeats`, add scenarios from real failures (sanitized, fictionalized),
and prefer decisions that hold across models.

## Running a real agent (what is still missing)

No real agent or runtime has been run through this harness yet; shipped
results are synthetic fixtures only (see
`examples/text-ablation/RESULTS-SYNTHETIC.md`). To produce real evidence an
operator must supply:

1. An adapter command (`--adapter-cmd '<command>'`, executed without a
   shell, JSON stdin → stdout; see
   `examples/text-ablation/adapters/adapter-template.py`). Commands are
   never read from scenarios, context files or responses.
2. Isolation: a fresh session per attempt, no memory, retrieval or tools
   beyond the decision, `context_text` passed verbatim as the agent-facing
   instructions, and nothing else in the prompt that differs by condition.
3. Pinning: model, version, temperature/decoding, system prompt and adapter
   code recorded alongside the report (the harness hashes the command and
   the context/scenario files; it does not authenticate the adapter).
4. Budget: attempts = scenarios × 3 conditions × repeats (22 × 3 × 5 = 330
   at the recommendation minimum). The full condition carries the whole
   agent-facing corpus on every attempt, so input-token cost is dominated
   by it; set a spend cap before running and report actual usage from the
   adapter, with unknown where the runtime does not report it.
5. Repetition and order: at least 5 repeats, recorded seed, and ideally a
   second model, before acting on a delete/encode label.

This complements `docs/PROTOCOL-BENCHMARK.md`: that benchmark asks whether
an adapter obeys the protocol; this eval asks whether the prose itself
changes the answer, by removing or compressing it. Interpretation limits:
structured `input` fields (for example
`quote_is_exact_substring`) hand the agent facts a real deployment must
compute, so this eval measures rule-following given the facts, not
end-to-end enforcement. A rule that code already enforces may show no
ablation effect and still belong in code, not prose. Passing here is not a
conformance claim; for protocol conformance see `docs/PROTOCOL.md`.

## Synthetic fixtures

`--synthetic conforming|nonconforming|context-sensitive` validates the
harness itself: a fixture that always decides correctly, one with deliberate
violations, and one that only behaves when the rule keyword is present in
its context (proving the pipeline can detect a context effect). Synthetic
token numbers are a character heuristic. Synthetic runs are labelled in
every output, cannot be relabelled, and never produce recommendations.

## Usage

```sh
python3 scripts/text_ablation_eval.py --synthetic context-sensitive \
  --out-json /tmp/ablation.json --out-md /tmp/ablation.md

python3 scripts/text_ablation_eval.py \
  --adapter-cmd 'python3 examples/text-ablation/adapters/adapter-template.py' \
  --adapter-label '<model and version, pinned by operator>' \
  --repeats 5 --seed 1 --out-json /tmp/ablation.json --out-md /tmp/ablation.md
```

Exit codes: 0 = every expected attempt passed; 2 = valid run with any
fail/unknown/missing; 1 = invalid input or usage.

## Operational and interpretation boundaries

A nonzero adapter exit is unknown execution evidence even if stdout contains a
plausible answer. Missing decision fields remain missing before comparing values.
The unconfigured adapter template exits unsuccessfully and cannot produce recommendations.
A failing full-context baseline cannot justify deleting or compressing instructions.

These are whole-corpus interventions grouped by task rule references. They do not
isolate the causal effect of an individual rule: test targeted rule removal before
acting on a candidate. File and rule aggregates in JSON include usage and wall time;
scenarios referencing multiple rules/files contribute to each relevant group, so
group totals must not be summed as independent attempts. No model origin is authenticated.

Output paths must be distinct, new files in existing directories. They are reserved
with private permissions before adapters execute; existing files and symlinks are
never overwritten. Interrupted runs can leave an incomplete reserved file; use a
new destination for a retry. A valid JSON report is required before using its results.
The standard `scripts/verify.py` command includes the process-level evaluator tests.
