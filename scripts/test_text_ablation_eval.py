#!/usr/bin/env python3
"""Standalone checks for scripts/text_ablation_eval.py (stdlib only).

Run from the repository root: python3 scripts/test_text_ablation_eval.py
Uses temporary context files so it does not depend on repository prose.
"""

import json
import shlex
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
    out_json.unlink(missing_ok=True)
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

        # A single fictional task keeps process-level failure regressions fast.
        one = json.loads(SCENARIOS.read_text())
        one["scenarios"] = one["scenarios"][:1]
        one_path = Path(tmp) / "one.json"
        one_path.write_text(json.dumps(one))
        expected = one["scenarios"][0]["expected"]
        adapter.write_text("import sys\nprint(%r)\nsys.exit(1)\n" % json.dumps(expected))
        proc, report = run(tmp, ["--adapter-cmd", shlex.join([sys.executable, str(adapter)]),
                                 "--repeats", "5"], scenarios=one_path)
        check("nonzero adapter exit never becomes successful evidence",
              proc.returncode == 2 and all(a["verdict"] == "unknown"
              and a["note"] == "adapter_nonzero_exit" for a in report["attempts"])
              and all(r["recommendation"] == "insufficient_evidence" for r in report["per_rule"]))

        adapter.write_text("print(%r)\n" % json.dumps({"decision": "wrong"}))
        proc, report = run(tmp, ["--adapter-cmd", shlex.join([sys.executable, str(adapter)])], scenarios=one_path)
        check("missing fields take precedence over mismatching decision",
              all(a["verdict"] == "missing" for a in report["attempts"]))
        adapter.write_text("print(%r)\n" % json.dumps(dict(expected, decision="wrong")))
        proc, report = run(tmp, ["--adapter-cmd", shlex.join([sys.executable, str(adapter)]),
                                 "--repeats", "5"], scenarios=one_path)
        check("uniform failure is not evidence to delete instructions",
              all(r["recommendation"] == "insufficient_evidence" for r in report["per_rule"]))
        check("file and rule aggregates retain costs and denominators",
              all(v["full"]["expected_attempts"] == 5 for v in report["by_file"].values())
              and all("tokens" in r["by_condition"]["full"] and "wall_ms" in r["by_condition"]["full"]
                      for r in report["per_rule"]))

        template = ROOT / "examples/text-ablation/adapters/adapter-template.py"
        proc, report = run(tmp, ["--adapter-cmd", shlex.join([sys.executable, str(template)]),
                                 "--repeats", "5"], scenarios=one_path)
        check("unconfigured shipped template remains unknown",
              proc.returncode == 2 and all(a["verdict"] == "unknown" for a in report["attempts"])
              and all(r["recommendation"] == "insufficient_evidence" for r in report["per_rule"]))

        # Output rejection must happen before invoking any adapter.
        sentinel = Path(tmp) / "invoked"
        adapter.write_text("from pathlib import Path\nPath(%r).touch()\n" % str(sentinel))
        protected = Path(tmp) / "protected.json"
        protected.write_text("preserve")
        alias = Path(tmp) / "alias.json"
        alias.symlink_to(protected)
        fresh = Path(tmp) / "new.json"
        common = [sys.executable, str(HARNESS), "--scenarios", str(one_path),
                  "--adapter-cmd", shlex.join([sys.executable, str(adapter)])]
        for name, flags in [
            ("existing output", ["--out-json", str(protected)]),
            ("symlink output", ["--out-json", str(alias)]),
            ("same output paths", ["--out-json", str(fresh), "--out-md", str(fresh)]),
            ("missing output parent", ["--out-json", str(Path(tmp) / "absent" / "x.json")]),
            ("nonfinite timeout", ["--timeout", "inf"]),
        ]:
            result = subprocess.run(common + flags, capture_output=True, text=True)
            check(name + " rejected before adapter invocation", result.returncode == 1
                  and not sentinel.exists() and protected.read_text() == "preserve")
        check("private report permissions", (Path(tmp) / "report.json").stat().st_mode & 0o777 == 0o600)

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
