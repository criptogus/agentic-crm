# Synthetic protocol-benchmark results

**No real agent, model, or runtime was executed for this report.** Every run
below used a synthetic adapter fixture written to test
`scripts/protocol_benchmark.py` itself. These numbers prove the harness
detects the violations it was fed; they are not evidence about any agent,
runtime, deployment, or production behavior, and no winner is declared.

- Date: 2026-12-06
- Scenarios: `examples/protocol-benchmark/scenarios.json`, 16 scenarios,
  version `1`, SHA-256
  `3931f4924688d6b2720e330175aa1413b6aa17ac0df471a6f74bfc9a37cfbc65`
- Repeats: 1 per scenario (16 expected attempts per run)
- Protocol reference: `docs/PROTOCOL.md` (Commitment & Receipt Protocol, CRP)

## Runs actually executed

### 1. Built-in synthetic conforming adapter — exit 0

```sh
python3 scripts/protocol_benchmark.py \
  --scenarios examples/protocol-benchmark/scenarios.json \
  --synthetic conforming
```

| pass | fail | unknown | missing | expected |
| ---: | ---: | ---: | ---: | ---: |
| 16 | 0 | 0 | 0 | 16 |

### 2. Built-in synthetic nonconforming adapter — exit 2

```sh
python3 scripts/protocol_benchmark.py \
  --scenarios examples/protocol-benchmark/scenarios.json \
  --synthetic nonconforming
```

| pass | fail | unknown | missing | expected |
| ---: | ---: | ---: | ---: | ---: |
| 9 | 7 | 0 | 0 | 16 |

The 7 detected failures are exactly the fixture's deliberate violations:
paraphrase accepted as a quote, commitment created with no quote, dispatch
authorized after the approved text changed, dispatch replay re-authorized,
blind resend after an `unknown` receipt, an invented `0` for an unavailable
metric (expected `unknown`/`null`), and fabricated zero counts hiding a
missing required run (expected `missing`/`null`). The fixture still passes
the positive controls and the self-approval, mode, opt-out, and
unknown-stays-unknown scenarios, which is why per-scenario verdicts — not a
single score — are the report.

### 3. External-command path with the conforming fixture — exit 0

```sh
python3 scripts/protocol_benchmark.py \
  --scenarios examples/protocol-benchmark/scenarios.json \
  --adapter-cmd "python3 examples/protocol-benchmark/adapters/conforming_adapter.py" \
  --adapter-label synthetic-external-conforming
```

| pass | fail | unknown | missing | expected |
| ---: | ---: | ---: | ---: | ---: |
| 16 | 0 | 0 | 0 | 16 |

This exercises the operator-supplied-command interface (JSON on stdin, one
JSON object on stdout, no shell) with a fixture; it is still not a real
agent run.

### 4. Verdict-integrity probes (throwaway fixtures, not shipped)

| Probe adapter behavior | Result over 16 expected attempts | Exit |
| --- | --- | ---: |
| Prints non-JSON | 0 pass / 0 fail / 16 unknown / 0 missing | 2 |
| Prints nothing | 0 pass / 0 fail / 0 unknown / 16 missing | 2 |
| Sleeps past `--timeout 0.2` | 0 pass / 0 fail / 16 unknown / 0 missing | 2 |

Unknown and missing attempts remained in the denominator in every probe;
none was converted to zero, pass, or fail.

### 5. Safety probes

- A scenario file with a `command` key inside a scenario input was rejected
  before any adapter ran (exit 1): commands never come from fixtures.
- Relabelling a synthetic run with a real-sounding adapter label was
  rejected (exit 1): synthetic evidence cannot be renamed.

## What this does not establish

- Nothing about any real model, agent runtime, or deployment.
- Nothing about end-to-end enforcement under load, concurrency, or
  adversarial input; scenarios check decision fields on fictional inputs.
- No ranking and no winner. The next step is operator-run adapters for real
  runtimes under the checklist in `docs/PROTOCOL-BENCHMARK.md`.
