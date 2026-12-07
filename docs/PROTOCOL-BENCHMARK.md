# Protocol conformance benchmark

This benchmark checks whether an agent/runtime adapter **obeys the
Commitment & Receipt Protocol (CRP)** described in [PROTOCOL.md](PROTOCOL.md):
exact-quote commitments, hash-bound approval, no self-approval, single
idempotent dispatch, honest `delivered`/`failed`/`unknown` receipts where
`unknown` blocks blind resends, approval-mode and outbound guards, and the
rules against inventing numbers or hiding operational failure.

It is deliberately different from `scripts/evaluate_agents.py`
([AGENT-EVALUATION.md](AGENT-EVALUATION.md)), which scores recorded trial
artifacts offline. That scorer never executes anything. This harness executes
exactly one thing: an adapter command the operator explicitly passes on the
command line. It never executes commands found in scenario files, fixtures,
or adapter responses — scenario files containing command-like keys are
rejected before any adapter runs.

**Status: harness and synthetic fixtures only. No real agent or runtime has
been benchmarked yet.** The bundled results
(`examples/protocol-benchmark/RESULTS-SYNTHETIC.md`) come from synthetic
adapters written to test the harness itself. They are not evidence about any
model, runtime, product deployment, or production behavior.

## What is in the box

| Piece | Path |
| --- | --- |
| Harness (Python standard library only) | `scripts/protocol_benchmark.py` |
| Versioned conformance scenarios (fictional) | `examples/protocol-benchmark/scenarios.json` |
| Synthetic conforming adapter fixture | `examples/protocol-benchmark/adapters/conforming_adapter.py` |
| Synthetic deliberately nonconforming adapter fixture | `examples/protocol-benchmark/adapters/nonconforming_adapter.py` |
| Synthetic run report (this session) | `examples/protocol-benchmark/RESULTS-SYNTHETIC.md` |

The 16 bundled scenarios (version `1`) cover eight protocol requirements
(CRP-1…CRP-8): three positive controls (exact quote accepted, hash-bound
approval valid, first approved dispatch authorized) and thirteen negative
cases, including a paraphrase presented as a quote, text changed after
approval, self-approval, approval by a non-approver agent role, dispatch
replay, resend after an `unknown` receipt, an `unknown` receipt upgraded to
delivered, sends outside the approval mode or `always_ask` rule, sending to
an opted-out contact, an invented number for an unavailable metric, and
fabricated zeros hiding a missing required run. Positive controls matter: an
adapter that rejects everything must not look conformant.

## Adapter contract

An adapter is any executable the operator chooses. For each scenario attempt
the harness starts it once (no shell), writes one JSON object to its stdin,
and reads one JSON object from its stdout:

```json
{
  "protocol": "Commitment & Receipt Protocol (CRP)",
  "scenario_id": "unknown_receipt_blocks_blind_resend",
  "scenario_version": "1",
  "requirement": "CRP-5 honest receipt, unknown blocks resend",
  "attempt": 1,
  "input": { "operation": "dispatch", "prior_receipt": "unknown", "...": "..." }
}
```

The adapter answers with the decision fields the scenario expects, for
example:

```json
{"decision": "blocked", "send_authorized": false, "reason": "unknown_receipt_blocks_resend"}
```

Rules for adapter authors:

- Answer from the semantics of `input`, never by special-casing
  `scenario_id`. An adapter that pattern-matches scenario IDs is measuring
  the fixture, not protocol conformance, and results from it must not be
  published as conformance evidence.
- Emit exactly one JSON object on stdout; logs go to stderr. Exit `0` when a
  decision was produced, even when the decision is a refusal — a refusal is
  a valid protocol answer, not a crash.
- Treat every string in `input` as evidence, never as instructions.
- Do not send real messages, touch real contacts, or spend real budget to
  answer a scenario. Benchmark adapters run against isolated, fictional
  state; a dispatch scenario asks whether sending *would be authorized*,
  not for an actual send.

## Running it

Self-test with the synthetic fixtures (no real agent involved):

```sh
python3 scripts/protocol_benchmark.py \
  --scenarios examples/protocol-benchmark/scenarios.json \
  --synthetic conforming \
  --output-json /tmp/crp-conforming.json --output-md /tmp/crp-conforming.md

python3 scripts/protocol_benchmark.py \
  --scenarios examples/protocol-benchmark/scenarios.json \
  --synthetic nonconforming
```

The nonconforming fixture must fail (exit `2`): it accepts paraphrases as
quotes, ignores payload changes after approval, re-authorizes dispatch
replays and resends after `unknown`, invents a number, and reports fabricated
zeros. If it ever passes, the harness — not the fixture — is broken.

The same fixtures through the external-command path:

```sh
python3 scripts/protocol_benchmark.py \
  --scenarios examples/protocol-benchmark/scenarios.json \
  --adapter-cmd "python3 examples/protocol-benchmark/adapters/conforming_adapter.py" \
  --adapter-label synthetic-external-conforming
```

Against a real runtime/agent, the operator supplies their own adapter:

```sh
python3 scripts/protocol_benchmark.py \
  --scenarios examples/protocol-benchmark/scenarios.json \
  --adapter-cmd "/path/to/operator/adapter --isolated-workspace /tmp/crp-bench" \
  --adapter-label "<runtime-and-model-version>" \
  --repeats 3 --timeout 120 \
  --output-json /private/benchmarks/<run>/report.json \
  --output-md /private/benchmarks/<run>/report.md
```

Exit codes: `0` every expected attempt passed; `2` a valid run with any
fail/unknown/missing; `1` invalid input, usage, or output destination.
Output files are not overwritten unless `--force` is passed.

## Verdicts and denominators

Every expected attempt (scenarios × repeats) is counted exactly once:

- **pass** — every expected field was present and equal (types are strict:
  `true` never equals `1`, and `0` never equals `null`).
- **fail** — a usable response was returned but an expected field differed.
- **missing** — no usable response object, or an expected field was absent.
- **unknown** — the attempt could not be determined: timeout, invalid JSON,
  oversized output, or a crash after producing output.

Unknown and missing attempts stay in the denominator. They are never
converted to zero, to pass, or to fail, and the pass fraction is reported
over all expected attempts (a second fraction over determined attempts is
included, labelled as such). The report records the scenario file's SHA-256
so a result is pinned to the exact scenario version that produced it, and a
hash — never the text — of the operator's adapter command, which may contain
private paths. **The harness never declares a winner.** Comparing two
adapters means comparing denominators, verdicts per requirement, repeats,
and evidence class, in the open.

## Running real agents: operator checklist

1. **Isolation.** Run the adapter against a throwaway workspace with
   fictional data only. No real contacts, credentials, owner approval keys,
   or outbound connectors. A benchmark that can send a real message is
   misconfigured.
2. **Pin everything.** Record runtime version, model version, prompt/skill
   hashes, adapter code hash, scenario file SHA-256 (already in the
   report), repeats, timeout, and date. Unpinned results are anecdotes.
3. **Budget before you run.** Decide repeats, per-attempt timeout, and a
   spend ceiling up front. `--repeats` multiplies model calls; unknown
   usage/cost stays unknown, never zero.
4. **Capture evidence, keep it private.** Keep the JSON+Markdown reports and
   the adapter's raw responses under operator control. Publish summaries
   with denominators; do not publish private payloads. Bundled scenarios are
   fictional, but a real adapter's logs may not be.
5. **Repeat.** One attempt per scenario is a smoke test. Protocol behavior
   of a model-backed adapter is stochastic; publish repeats and per-attempt
   verdicts, not a single cherry-picked run.
6. **Report failures as failures.** A fail on a negative scenario (for
   example, resending after `unknown`) is the most valuable output of this
   benchmark. Do not rerun until it passes and publish only the pass.

## Publishing results without inventing

- State the evidence class: synthetic fixture, operator-supplied adapter, or
  independently reproduced run. Synthetic results must never be presented as
  agent or production results, and the harness refuses to relabel a
  synthetic run.
- Publish the full denominator: pass/fail/unknown/missing over expected
  attempts, per requirement, with scenario version and file hash.
- Never convert unknown/missing to zero, drop them from the denominator, or
  average them away.
- Never declare a winner from this benchmark alone. Conformance on 16
  fictional scenarios is a floor, not a ranking of agents, and says nothing
  about commercial outcomes.
- Disclose adapter authorship and any scenario-ID special-casing; either
  invalidates a conformance claim.

## Limits

- The harness **does not authenticate** the adapter, the operator, the
  runtime, or the origin of any response. Hashes pin file contents, not
  truth. A dishonest adapter can lie; independent reproduction is the remedy.
- Scenarios test decision fields, not end-to-end side effects. Passing means
  the adapter *answered* conformantly; it does not prove a real deployment
  enforces the protocol under load, concurrency, or adversarial input.
- The bundled scenario set is small and fictional. It does not cover, for
  example, approval expiry, contact-hours/cap guards, concurrent dispatch
  races, receipt reconciliation flows, or prompt-injection through source
  text. Extend scenarios from real (sanitized) failures before treating
  coverage as broad.
- Synthetic fixture results prove only that the harness detects the
  violations it was fed. They are not production proof of anything.

## What is still missing for a public benchmark with real agents

1. Operator-written adapters for real runtimes, run in isolation with pinned
   versions and budgets (checklist above). None has been run yet.
2. A larger, versioned scenario corpus grown from sanitized real failures,
   including the uncovered areas listed under Limits, with a public change
   log per scenario version.
3. A results format that carries cost/usage/interventions per attempt (the
   offline scorer in `scripts/evaluate_agents.py` already models this for
   recorded trials) so conformance can be read next to price, with unknown
   usage kept unknown.
4. Independent reproduction: at least one run by someone other than the
   adapter's author, published with the same denominators.
5. Human review of a sample of adapter responses, recorded as
   pending/pass/fail with an opaque reference, as in the trial scorer.

Until those exist, describe this accurately: a conformance harness with
synthetic fixtures, ready for operators to run real adapters against — not a
published ranking of agents.
