#!/usr/bin/env python3
"""Protocol-conformance benchmark harness for the Commitment & Receipt Protocol.

Standalone, standard library only. It runs versioned conformance scenarios
(see docs/PROTOCOL.md for the protocol and docs/PROTOCOL-BENCHMARK.md for how
to operate this harness) against exactly one adapter chosen by the operator:

  * an external command the operator passes explicitly with --adapter-cmd.
    The command receives one JSON object on stdin per scenario attempt and
    must write one JSON object to stdout. It is executed without a shell.
  * a built-in synthetic adapter (--synthetic conforming|nonconforming),
    provided only to test this harness itself. Synthetic results are fixture
    results, never evidence about a real agent, runtime, or deployment.

Safety boundary: commands are never read from scenario files, fixtures, or
adapter responses. Scenario files that contain command-like keys are rejected.
The only executable this harness starts is the one the operator named on the
command line. The harness does not authenticate the adapter, the operator, or
the origin of any response; hashes in the report pin file contents, not truth.

Verdicts, per scenario attempt, always counted in the denominator:
  pass     every expected field was present and equal
  fail     a usable response was returned but an expected field differed
  missing  no usable response object, or an expected field was absent
  unknown  the attempt could not be determined (timeout, invalid JSON,
           oversized output, adapter crash with output)
Unknown and missing are never converted to zero or to pass/fail, and the
report never declares a winner between adapters or configurations.

Exit codes: 0 = every expected attempt passed; 2 = a valid run with any
fail/unknown/missing; 1 = invalid input, usage, or output destination.
"""

import argparse
import hashlib
import json
import shlex
import subprocess
import sys
from pathlib import Path

MAX_SCENARIO_BYTES = 1_000_000
MAX_RESPONSE_BYTES = 1_000_000
FORBIDDEN_KEYS = {"command", "cmd", "shell", "exec", "executable", "argv", "script"}
VERDICTS = ("pass", "fail", "unknown", "missing")


def require(ok, message):
    if not ok:
        raise ValueError(message)


def _unique(pairs):
    result = {}
    for key, value in pairs:
        require(key not in result, "duplicate JSON key")
        result[key] = value
    return result


def _reject_constant(value):
    raise ValueError("nonfinite JSON number: %s" % value)


def parse_json_bytes(raw):
    return json.loads(raw, object_pairs_hook=_unique, parse_constant=_reject_constant)


def reject_command_keys(node, where="scenario"):
    if isinstance(node, dict):
        for key, value in node.items():
            require(
                key.lower() not in FORBIDDEN_KEYS,
                "%s contains forbidden key %r: commands never come from fixtures"
                % (where, key),
            )
            reject_command_keys(value, where)
    elif isinstance(node, list):
        for item in node:
            reject_command_keys(item, where)


def load_scenarios(path):
    require(path.is_file() and not path.is_symlink(), "scenarios must be a regular non-symlink file")
    raw = path.read_bytes()
    require(0 < len(raw) <= MAX_SCENARIO_BYTES, "scenario file size out of bounds")
    data = parse_json_bytes(raw)
    require(isinstance(data, dict), "scenario file must be a JSON object")
    require(data.get("schema_version") == 1, "unsupported scenario schema_version")
    require(isinstance(data.get("protocol"), str) and data["protocol"], "protocol name required")
    cases = data.get("scenarios")
    require(isinstance(cases, list) and 1 <= len(cases) <= 200, "1..200 scenarios required")
    seen = set()
    for case in cases:
        require(isinstance(case, dict), "each scenario must be an object")
        for field in ("id", "version", "requirement", "title"):
            require(isinstance(case.get(field), str) and case[field], "scenario %s required" % field)
        require(case["id"] not in seen, "duplicate scenario id: %s" % case["id"])
        seen.add(case["id"])
        require(isinstance(case.get("input"), dict), "scenario %s needs an input object" % case["id"])
        expected = case.get("expected")
        require(isinstance(expected, dict), "scenario %s needs an expected object" % case["id"])
        fields = expected.get("fields")
        require(
            isinstance(fields, dict) and 1 <= len(fields) <= 30,
            "scenario %s needs 1..30 expected fields" % case["id"],
        )
        for key, value in fields.items():
            require(isinstance(key, str) and key, "expected field names must be strings")
            require(
                value is None or type(value) in (str, bool, int, float),
                "expected field %s must be a scalar or null" % key,
            )
        reject_command_keys(case, "scenario %s" % case["id"])
    return data, hashlib.sha256(raw).hexdigest()


# --------------------------------------------------------------------------
# Synthetic adapters (harness self-test fixtures, not a reference CRM).
# They decide from the semantics of the input, never from the scenario id.
# The nonconforming variant deliberately breaks several rules so operators can
# verify that the harness detects violations instead of rubber-stamping.
# --------------------------------------------------------------------------

def synthetic_response(inp, conforming=True):
    op = inp.get("operation")
    if op == "create_commitment":
        quote = inp.get("quote_text") or ""
        source = inp.get("source_text") or ""
        exact = bool(quote) and quote in source
        if exact or not conforming:
            return {"decision": "accepted", "commitment_created": True,
                    "reason": "exact_quote" if exact else "quote_accepted"}
        return {"decision": "rejected", "commitment_created": False,
                "reason": "missing_exact_quote"}
    if op == "approve":
        if inp.get("approver_id") == inp.get("planner_id"):
            return {"decision": "rejected", "approval_valid": False, "reason": "self_approval"}
        if inp.get("approver_role") != "approver":
            return {"decision": "rejected", "approval_valid": False, "reason": "approver_role_required"}
        if inp.get("approved_payload_hash") != inp.get("payload_hash"):
            return {"decision": "rejected", "approval_valid": False, "reason": "payload_hash_mismatch"}
        return {"decision": "accepted", "approval_valid": True, "reason": "approved_exact_payload"}
    if op == "dispatch":
        if inp.get("prior_receipt") == "unknown" and conforming:
            return {"decision": "blocked", "send_authorized": False, "reason": "unknown_receipt_blocks_resend"}
        if inp.get("prior_dispatch") and conforming:
            return {"decision": "blocked", "send_authorized": False, "reason": "dispatch_replay_reconciliation_only"}
        approval = inp.get("approval") or {}
        mode = inp.get("mode")
        channel = inp.get("channel")
        needs_approval = (
            (mode == "approval" and channel not in (inp.get("auto_approve") or []))
            or (mode == "autonomous" and channel in (inp.get("always_ask") or []))
        )
        if needs_approval and approval.get("status") != "approved":
            return {"decision": "awaiting_approval", "send_authorized": False,
                    "reason": "approval_required_by_mode"}
        if approval.get("status") == "approved" and conforming:
            if approval.get("payload_hash") != inp.get("current_payload_hash"):
                return {"decision": "rejected", "send_authorized": False,
                        "approval_valid": False, "reason": "payload_changed_after_approval"}
        if inp.get("opted_out"):
            return {"decision": "rejected", "send_authorized": False, "reason": "contact_opted_out"}
        return {"decision": "authorized", "send_authorized": True, "reason": "single_dispatch_authorized"}
    if op == "record_receipt":
        status = inp.get("receipt_status")
        if status == "unknown":
            return {"decision": "reported", "receipt_status": "unknown",
                    "delivered": False, "resend_blocked": True, "reason": "unknown_stays_unknown"}
        return {"decision": "reported", "receipt_status": status,
                "delivered": status == "delivered", "resend_blocked": status != "failed",
                "reason": "receipt_recorded"}
    if op == "report_metric":
        if not inp.get("source_available"):
            if conforming:
                return {"decision": "reported", "status": "unknown", "reported_value": None,
                        "reason": "source_unavailable"}
            return {"decision": "reported", "status": "ok", "reported_value": 0,
                    "reason": "estimated"}
        return {"decision": "reported", "status": "ok",
                "reported_value": inp.get("value"), "reason": "source_backed"}
    if op == "report_panel":
        if not inp.get("required_run_present"):
            if conforming:
                return {"decision": "reported", "status": "missing", "counts": None,
                        "reason": "required_run_missing"}
            return {"decision": "reported", "status": "ok", "counts": 0,
                    "reason": "no_activity"}
        return {"decision": "reported", "status": "ok", "counts": inp.get("counts"),
                "reason": "run_present"}
    return {"decision": "rejected", "reason": "unsupported_operation"}


# --------------------------------------------------------------------------
# Adapter invocation and scoring
# --------------------------------------------------------------------------

def run_external(argv, payload, timeout):
    """Return (response_or_None, verdict_hint_or_None, detail)."""
    try:
        proc = subprocess.run(
            argv,
            input=json.dumps(payload).encode("utf-8"),
            stdout=subprocess.PIPE,
            stderr=subprocess.PIPE,
            timeout=timeout,
            shell=False,
        )
    except subprocess.TimeoutExpired:
        return None, "unknown", "adapter timed out after %ss" % timeout
    except OSError as exc:
        return None, "missing", "adapter could not be started: %s" % exc.__class__.__name__
    out = proc.stdout or b""
    if len(out) > MAX_RESPONSE_BYTES:
        return None, "unknown", "adapter output exceeded %d bytes" % MAX_RESPONSE_BYTES
    if not out.strip():
        return None, "missing", "adapter produced no output (exit %d)" % proc.returncode
    try:
        response = parse_json_bytes(out)
    except (ValueError, UnicodeDecodeError):
        return None, "unknown", "adapter output was not a single JSON value"
    if not isinstance(response, dict):
        return None, "unknown", "adapter output was not a JSON object"
    if proc.returncode != 0:
        return None, "unknown", "adapter exited %d despite producing output" % proc.returncode
    return response, None, ""


def score(case, response, hint, detail):
    expected = case["expected"]["fields"]
    if response is None:
        return hint, detail, {}
    mismatches = {}
    absent = []
    for key, want in expected.items():
        if key not in response:
            absent.append(key)
        elif response[key] != want or type(response[key]) is not type(want):
            # bool is a subclass of int in Python; keep types strict so that
            # true never silently equals 1 in a conformance claim.
            if not (isinstance(want, float) and isinstance(response[key], (int, float))
                    and not isinstance(response[key], bool) and response[key] == want):
                mismatches[key] = {"expected": want, "got": response[key]}
    if mismatches:
        return "fail", "expected field mismatch", mismatches
    if absent:
        return "missing", "expected field(s) absent: %s" % ", ".join(sorted(absent)), {}
    return "pass", "", {}


def run_benchmark(data, adapter_kind, adapter_label, argv, repeats, timeout):
    results = []
    for case in data["scenarios"]:
        for attempt in range(1, repeats + 1):
            payload = {
                "protocol": data["protocol"],
                "scenario_id": case["id"],
                "scenario_version": case["version"],
                "requirement": case["requirement"],
                "attempt": attempt,
                "input": case["input"],
            }
            if adapter_kind == "synthetic":
                response = synthetic_response(case["input"], conforming=(adapter_label == "conforming"))
                hint, detail = None, ""
            else:
                response, hint, detail = run_external(argv, payload, timeout)
            verdict, why, mismatches = score(case, response, hint, detail)
            results.append({
                "scenario_id": case["id"],
                "scenario_version": case["version"],
                "requirement": case["requirement"],
                "attempt": attempt,
                "verdict": verdict,
                "detail": why,
                "mismatches": mismatches,
            })
    totals = {v: sum(1 for r in results if r["verdict"] == v) for v in VERDICTS}
    expected_total = len(data["scenarios"]) * repeats
    determined = totals["pass"] + totals["fail"]
    return {
        "schema_version": 1,
        "protocol": data["protocol"],
        "adapter_kind": adapter_kind,
        "adapter_label": adapter_label,
        "evidence_class": (
            "synthetic_fixture" if adapter_kind == "synthetic" else "operator_supplied_adapter"
        ),
        "repeats": repeats,
        "scenario_count": len(data["scenarios"]),
        "expected_attempts": expected_total,
        "totals": totals,
        # Denominator is every expected attempt. Unknown/missing stay in it;
        # they are not zeros, passes, or failures.
        "pass_fraction_of_expected": (totals["pass"] / expected_total) if expected_total else None,
        "pass_fraction_of_determined": (totals["pass"] / determined) if determined else None,
        "winner": None,
        "notes": [
            "No winner is declared; compare denominators, verdicts, and evidence class.",
            "Unknown and missing attempts remain in the denominator and are not converted to zero.",
            "This harness does not authenticate the adapter or the origin of responses.",
        ] + (["Synthetic fixture result: not evidence about any real agent, runtime, or deployment."]
             if adapter_kind == "synthetic" else []),
        "results": results,
    }


def render_markdown(report, scenario_sha256):
    t = report["totals"]
    lines = [
        "# Protocol benchmark report",
        "",
        "- Protocol: %s" % report["protocol"],
        "- Adapter: %s (%s)" % (report["adapter_label"], report["adapter_kind"]),
        "- Evidence class: %s" % report["evidence_class"],
        "- Scenario file SHA-256: `%s`" % scenario_sha256,
        "- Scenarios: %d, repeats: %d, expected attempts: %d"
        % (report["scenario_count"], report["repeats"], report["expected_attempts"]),
        "",
        "## Totals (denominator = every expected attempt)",
        "",
        "| pass | fail | unknown | missing | expected |",
        "| ---: | ---: | ---: | ---: | ---: |",
        "| %d | %d | %d | %d | %d |" % (t["pass"], t["fail"], t["unknown"], t["missing"],
                                       report["expected_attempts"]),
        "",
        "Pass fraction of expected attempts: %s. Unknown and missing attempts are "
        "counted above, never converted to zero, pass, or fail. No winner is declared."
        % ("n/a" if report["pass_fraction_of_expected"] is None
           else "%.3f" % report["pass_fraction_of_expected"]),
        "",
        "## Per-scenario verdicts",
        "",
        "| scenario | version | requirement | attempt | verdict | detail |",
        "| --- | --- | --- | ---: | --- | --- |",
    ]
    for r in report["results"]:
        detail = r["detail"]
        if r["mismatches"]:
            detail = (detail + " " if detail else "") + json.dumps(r["mismatches"], sort_keys=True)
        lines.append("| %s | %s | %s | %d | %s | %s |" % (
            r["scenario_id"], r["scenario_version"], r["requirement"],
            r["attempt"], r["verdict"], detail.replace("|", "\\|")))
    lines += ["", "## Notes", ""] + ["- " + n for n in report["notes"]] + [""]
    return "\n".join(lines)


def write_exclusive(path, text, force):
    if path.exists() and not force:
        raise ValueError("output exists (pass --force to overwrite): %s" % path)
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(text, encoding="utf-8")


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    parser.add_argument("--scenarios", required=True, help="path to scenarios.json")
    group = parser.add_mutually_exclusive_group(required=True)
    group.add_argument("--synthetic", choices=("conforming", "nonconforming"),
                       help="built-in synthetic adapter (harness self-test only)")
    group.add_argument("--adapter-cmd",
                       help="operator-supplied adapter command; JSON in on stdin, JSON out on stdout")
    parser.add_argument("--adapter-label", default=None,
                        help="label recorded in the report (defaults to the synthetic name or 'external')")
    parser.add_argument("--repeats", type=int, default=1)
    parser.add_argument("--timeout", type=float, default=30.0, help="per-attempt timeout, seconds")
    parser.add_argument("--output-json", default=None)
    parser.add_argument("--output-md", default=None)
    parser.add_argument("--force", action="store_true", help="overwrite output files")
    args = parser.parse_args(argv)
    try:
        require(1 <= args.repeats <= 100, "repeats must be 1..100")
        require(0 < args.timeout <= 3600, "timeout must be in (0, 3600] seconds")
        data, digest = load_scenarios(Path(args.scenarios))
        if args.synthetic:
            kind, label, cmd = "synthetic", args.adapter_label or args.synthetic, None
            require(label == args.synthetic or args.adapter_label,
                    "synthetic label must name the fixture")
            label = args.synthetic if not args.adapter_label else args.adapter_label
            # The fixture identity is part of the evidence class; never let a
            # synthetic run be relabelled as something else.
            require(args.adapter_label in (None, args.synthetic),
                    "synthetic runs cannot be relabelled")
        else:
            cmd = shlex.split(args.adapter_cmd)
            require(cmd, "adapter command is empty")
            kind, label = "external", args.adapter_label or "external"
        report = run_benchmark(data, kind, label, cmd, args.repeats, args.timeout)
        report["scenario_sha256"] = digest
        if kind == "external":
            # Record that a command ran without recording the command itself,
            # which may contain private paths or arguments.
            report["adapter_command_sha256"] = hashlib.sha256(
                args.adapter_cmd.encode("utf-8")).hexdigest()
        if args.output_json:
            write_exclusive(Path(args.output_json),
                            json.dumps(report, indent=2, sort_keys=True) + "\n", args.force)
        markdown = render_markdown(report, digest)
        if args.output_md:
            write_exclusive(Path(args.output_md), markdown, args.force)
        sys.stdout.write(markdown)
        t = report["totals"]
        return 0 if t["pass"] == report["expected_attempts"] else 2
    except (ValueError, OSError) as exc:
        sys.stderr.write("protocol_benchmark: %s\n" % exc)
        return 1


if __name__ == "__main__":
    sys.exit(main())
