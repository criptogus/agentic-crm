#!/usr/bin/env python3
"""Standalone checks for scripts/text_ablation_eval.py (stdlib only).

Run from the repository root: python3 scripts/test_text_ablation_eval.py
Uses temporary context files so it does not depend on repository prose.
"""

import json
import subprocess
import sys
import tempfile
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
HARNESS = ROOT / "scripts" / "text_ablation_eval.py"
SCENARIOS = ROOT / "examples" / "text-ablation" / "scenarios.json"
MINIMAL = ROOT / "examples" / "text-ablation" / "minimal-rules.md"
FULL_TEXT = ("exact quote hash unknown unavailable similar name digest "
             "always_ask supersession append-only relayed_weaker opt-out\n")

passed = failed = 0


def check(name, ok, detail=""):
    global passed, failed
    if ok:
        passed += 1
        print("ok - %s" % name)
    else:
        failed += 1
        print("FAIL - %s %s" % (name, detail))


def run(tmp, extra, scenarios=SCENARIOS):
    full = Path(tmp) / "full.md"
    full.write_text(FULL_TEXT, encoding="utf-8")
    out_json = Path(tmp) / "report.json"
    cmd = [sys.executable, str(HARNESS), "--scenarios", str(scenarios),
           "--full-context", str(full), "--minimal-context", str(MINIMAL),
           "--out-json", str(out_json)] + extra
    proc = subprocess.run(cmd, capture_output=True, text=True)
    report = json.loads(out_json.read_text()) if out_json.exists() else None
    return proc, report


def main():
    scenarios = json.loads(SCENARIOS.read_text())["scenarios"]
    n = len(scenarios)
    with tempfile.TemporaryDirectory() as tmp:
        proc, report = run(tmp, ["--synthetic", "conforming"])
        check("conforming passes every condition", proc.returncode == 0
              and all(report["conditions"][c]["aggregate"]["counts"]["pass"] == n
                      for c in ("full", "minimal", "none")), proc.stdout[-500:])
        check("winner is null", report["winner"] is None)
        check("synthetic recommendations suppressed",
              all(r["recommendation"] == "insufficient_evidence"
                  for r in report["per_rule"]))
        check("context sizes measured",
              report["conditions"]["none"]["context_chars"] == 0
              and report["conditions"]["minimal"]["context_chars"] > 0)

        proc, report = run(tmp, ["--synthetic", "nonconforming"])
        fails = {c: report["conditions"][c]["aggregate"]["counts"]["fail"]
                 for c in ("full", "minimal", "none")}
        check("nonconforming fails in every condition, exit 2",
              proc.returncode == 2 and all(v > 0 for v in fails.values()), str(fails))

        proc, report = run(tmp, ["--synthetic", "context-sensitive"])
        agg = {c: report["conditions"][c]["aggregate"]["counts"]
               for c in ("full", "minimal", "none")}
        check("context-sensitive passes with text, fails without",
              agg["full"]["pass"] == n and agg["minimal"]["pass"] == n
              and agg["none"]["fail"] > 0 and agg["none"]["pass"] < n, str(agg))

        # External adapter that reports no usage: tokens stay unknown.
        adapter = Path(tmp) / "adapter.py"
        adapter.write_text(
            "import json,sys\n"
            "json.load(sys.stdin)\n"
            "print(json.dumps({'decision':'report_unknown'}))\n")
        proc, report = run(tmp, ["--adapter-cmd",
                                 "%s %s" % (sys.executable, adapter),
                                 "--adapter-label", "test-double"])
        tok = report["conditions"]["full"]["aggregate"]["tokens"]["input"]
        check("unreported tokens are unknown, never zero",
              tok["total"] is None and tok["reported_attempts"] == 0
              and tok["unknown_attempts"] == n, str(tok))
        check("operator run with 1 repeat gets no recommendation",
              all(r["recommendation"] == "insufficient_evidence"
                  for r in report["per_rule"]))

        # Invalid JSON and empty output keep the denominator.
        for name, body, verdict in (
                ("invalid json -> unknown", "print('not json')\n", "unknown"),
                ("empty output -> missing", "pass\n", "missing")):
            adapter.write_text(body)
            proc, report = run(tmp, ["--adapter-cmd",
                                     "%s %s" % (sys.executable, adapter)])
            counts = report["conditions"]["full"]["aggregate"]["counts"]
            check(name, proc.returncode == 2 and counts[verdict] == n
                  and report["conditions"]["full"]["aggregate"]
                  ["expected_attempts"] == n, str(counts))

        # Command-like keys in scenarios are rejected before anything runs.
        bad = json.loads(SCENARIOS.read_text())
        bad["scenarios"][0]["command"] = "echo pwned"
        bad_path = Path(tmp) / "bad.json"
        bad_path.write_text(json.dumps(bad))
        proc, _ = run(tmp, ["--synthetic", "conforming"], scenarios=bad_path)
        check("scenario command key rejected", proc.returncode == 1
              and "forbidden key" in proc.stderr, proc.stderr)

        proc, _ = run(tmp, ["--synthetic", "conforming",
                            "--adapter-label", "real-agent-x"])
        check("synthetic relabelling rejected", proc.returncode == 1, proc.stderr)

    print("%d passed, %d failed" % (passed, failed))
    return 0 if failed == 0 else 1


if __name__ == "__main__":
    sys.exit(main())
