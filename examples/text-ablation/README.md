# Text-ablation examples

- `scenarios.json` — 22 fictional tasks, each testing one claim made by
  agent-facing prose, with `rule_refs` naming the file and rule.
- `minimal-rules.md` — the minimal condition: one compressed imperative
  line per normative rule, nothing else.
- `adapters/adapter-template.py` — operator template for wiring a real,
  pinned agent runtime (JSON stdin → stdout, usage reported or unknown).
- `RESULTS-SYNTHETIC.md` — harness-validation results actually executed.
  Synthetic only; no real agent has been run yet.

Method, metrics, interpretation and the real-agent runbook:
`docs/TEXT-ABLATION-EVAL.md`. Harness: `scripts/text_ablation_eval.py`.
