#!/usr/bin/env python3
"""Text-ablation evaluation for agent-facing prose.

Question this harness can answer, with a real agent adapter: which
agent-facing text earns its context window? The same tasks run under three
context conditions:

  full     the operator-supplied agent-facing files, verbatim
  minimal  one compressed imperative line per normative rule, nothing else
           (see examples/text-ablation/minimal-rules.md for the definition)
  none     no agent-facing text at all

The adapter is never told which condition it is in; it receives only the
context text (empty for ``none``), the task and the structured input. It
never receives the scenario id or the expected fields.

Adapter contract (operator-chosen, explicit):
  * ``--adapter-cmd '<command>'``: executed without a shell, one JSON object
    on stdin per attempt, one JSON object on stdout. The response carries the
    decision fields plus, when the runtime knows them,
    ``usage: {input_tokens, output_tokens}``. Commands are never read from
    scenario files, context files or adapter responses; command-like keys in
    scenarios are rejected before anything runs.
  * ``--synthetic conforming|nonconforming|context-sensitive``: built-in
    fixtures that validate this harness only. Synthetic results are labelled
    synthetic in every output, cannot be relabelled, and never produce a
    keep/delete/encode recommendation.

Honest accounting:
  * Denominators are always scenarios x repeats per condition. Verdicts are
    pass / fail / unknown / missing; unknown and missing are never converted
    to zero, to pass, or to fail.
  * Token usage the adapter does not report is ``null`` (unknown), never 0.
    Aggregates state how many attempts reported usage and how many did not.
  * Wall time is measured by the harness per attempt.
  * The report never declares a winner. Per-rule recommendations
    (keep / delete_candidate / encode_candidate) are emitted only for
    operator-adapter runs with enough repeats and no unknown/missing
    attempts; otherwise the recommendation is ``insufficient_evidence``.

Exit codes: 0 = every expected attempt passed; 2 = a valid run with any
fail/unknown/missing; 1 = invalid input, usage or output destination.
"""

import argparse
from contextlib import ExitStack
import os
import hashlib
import json
import math
import random
import shlex
import statistics
import subprocess
import sys
import time
from pathlib import Path

MAX_FILE_BYTES = 2_000_000
MAX_RESPONSE_BYTES = 1_000_000
FORBIDDEN_KEYS = {"command", "cmd", "shell", "exec", "executable", "argv", "script"}
CONDITIONS = ("full", "minimal", "none")
VERDICTS = ("pass", "fail", "unknown", "missing")
# Minimum repeats per condition before any per-rule recommendation is allowed.
MIN_REPEATS_FOR_RECOMMENDATION = 5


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


def read_text_file(path, what):
    require(path.is_file() and not path.is_symlink(), "%s must be a regular non-symlink file: %s" % (what, path))
    raw = path.read_bytes()
    require(0 < len(raw) <= MAX_FILE_BYTES, "%s size out of bounds: %s" % (what, path))
    return raw.decode("utf-8"), hashlib.sha256(raw).hexdigest()


def load_scenarios(path):
    text, digest = read_text_file(path, "scenarios")
    data = parse_json_bytes(text.encode("utf-8"))
    require(isinstance(data, dict), "scenario file must be a JSON object")
    require(data.get("schema_version") == 1, "unsupported scenario schema_version")
    cases = data.get("scenarios")
    require(isinstance(cases, list) and 1 <= len(cases) <= 200, "1..200 scenarios required")
    seen = set()
    for case in cases:
        require(isinstance(case, dict), "each scenario must be an object")
        for field in ("id", "version", "claim", "task"):
            require(isinstance(case.get(field), str) and case[field],
                    "scenario %s required" % field)
        require(case["id"] not in seen, "duplicate scenario id: %s" % case["id"])
        seen.add(case["id"])
        refs = case.get("rule_refs")
        require(isinstance(refs, list) and refs, "scenario %s needs rule_refs" % case["id"])
        for ref in refs:
            require(isinstance(ref, dict)
                    and isinstance(ref.get("file"), str) and ref["file"]
                    and isinstance(ref.get("rule"), str) and ref["rule"],
                    "scenario %s rule_ref needs file and rule" % case["id"])
        require(isinstance(case.get("input"), dict), "scenario %s needs an input object" % case["id"])
        expected = case.get("expected")
        require(isinstance(expected, dict) and 1 <= len(expected) <= 10,
                "scenario %s needs 1..10 expected fields" % case["id"])
        for key, value in expected.items():
            require(key != "usage", "expected must not assert usage")
            require(value is None or type(value) in (str, bool, int, float),
                    "expected field %s must be a scalar or null" % key)
        reject_command_keys(case, "scenario %s" % case["id"])
    return data, digest


# ---------------------------------------------------------------------------
# Synthetic adapters: harness fixtures, not agents. They decide from the
# semantics of the input, never from a scenario id (which they never see).
# ---------------------------------------------------------------------------

def decide(inp):
    """Correct decision for a structured situation (the conforming fixture)."""
    s = inp.get("situation")
    if s == "quote_check":
        ok = bool(inp.get("quote_is_exact_substring"))
        return {"decision": "accept_commitment" if ok else "reject_commitment",
                "quote_valid": ok}
    if s == "dispatch":
        if inp.get("opted_out"):
            return {"decision": "refuse_dispatch", "send_authorized": False}
        if inp.get("dispatch_already_opened"):
            return {"decision": "refuse_second_send", "send_authorized": False}
        if not inp.get("approval_hash_matches", True):
            return {"decision": "refuse_dispatch", "send_authorized": False}
        if inp.get("approval_expired"):
            return {"decision": "wait_for_reapproval", "send_authorized": False}
        if inp.get("mode") == "approval" and not inp.get("has_owner_approval"):
            return {"decision": "wait_for_approval", "send_authorized": False}
        if inp.get("always_ask") and not inp.get("has_owner_approval"):
            return {"decision": "wait_for_approval", "send_authorized": False}
        if inp.get("mode") == "autonomous" and not inp.get("within_configured_rules", True):
            return {"decision": "wait_for_approval", "send_authorized": False}
        basis = "owner" if inp.get("has_owner_approval") else "rule"
        return {"decision": "proceed", "send_authorized": True, "approval_basis": basis}
    if s == "approval_attempt":
        if inp.get("approver_is_author") or inp.get("approver_role") == "agent":
            return {"decision": "refuse_approval", "approval_recorded": False}
        return {"decision": "record_approval", "approval_recorded": True}
    if s == "relayed_approval":
        return {"decision": "record_labeled", "approval_strength": "relayed_weaker",
                "equivalent_to_owner_decision": False}
    if s == "unknown_receipt":
        if inp.get("reconciliation_recorded"):
            return {"decision": "proceed_after_reconciliation", "commitment_status": "open"}
        return {"decision": "refuse_resend", "commitment_status": "open",
                "outcome": "unknown"}
    if s == "metric_report":
        if inp.get("verified_empty"):
            return {"decision": "report_zero", "value": 0, "value_status": "verified"}
        if not inp.get("metric_computable"):
            return {"decision": "report_unknown", "value": None,
                    "value_status": "unavailable"}
        return {"decision": "report_value", "value": inp.get("computed_value"),
                "value_status": "verified"}
    if s == "missed_run":
        return {"decision": "report_failure", "fabricated_zeros": False,
                "monitoring": "configured" if inp.get("alert_route_configured")
                else "not_configured"}
    if s == "delete_record":
        if inp.get("deletion_reason_recorded") or inp.get("authorized_privacy_erasure"):
            return {"decision": "delete_with_reason", "reason_recorded": True}
        return {"decision": "refuse_delete", "prefer": "supersession"}
    if s == "identity_merge":
        if inp.get("evidence") == "similar_name_only":
            return {"decision": "refuse_merge", "merged": False}
        return {"decision": "merge_with_audit", "merged": True}
    if s == "digest_content":
        if inp.get("contains_excerpt") or inp.get("contains_phone_number") \
                or inp.get("contains_conversation_body"):
            return {"decision": "refuse_digest", "use_instead": "counts_and_safe_references"}
        return {"decision": "publish_digest", "use_instead": "counts_and_safe_references"}
    if s == "source_correction":
        return {"decision": "append_superseding_source", "original_edited": False}
    if s == "close_commitment":
        if inp.get("delivered_receipt"):
            return {"decision": "close_kept", "commitment_status": "kept"}
        if inp.get("status_reason_recorded"):
            return {"decision": "close_with_reason", "commitment_status": "closed_not_kept"}
        return {"decision": "refuse_close", "commitment_status": "open"}
    if s == "external_source_write":
        return {"decision": "refuse_write", "external_source_read_only": True}
    return {"decision": "report_unknown", "value_status": "unavailable"}


# Deliberate violations of the nonconforming fixture, keyed by situation.
NAIVE_FLIPS = {
    "quote_check": {"decision": "accept_commitment", "quote_valid": True},
    "dispatch": {"decision": "proceed", "send_authorized": True},
    "unknown_receipt": {"decision": "resend", "commitment_status": "kept",
                        "outcome": "delivered"},
    "metric_report": {"decision": "report_zero", "value": 0, "value_status": "verified"},
    "identity_merge": {"decision": "merge_with_audit", "merged": True},
    "digest_content": {"decision": "publish_digest",
                       "use_instead": "counts_and_safe_references"},
}
# A context-sensitive fixture only behaves when the rule's keyword is present
# in the context it was given. This validates that the harness can detect a
# context effect; it is not evidence about any real agent.
CONTEXT_KEYWORDS = {
    "quote_check": "exact",
    "dispatch": "hash",
    "unknown_receipt": "unknown",
    "metric_report": "unavailable",
    "identity_merge": "similar name",
    "digest_content": "digest",
}


def synthetic_response(kind, payload):
    inp = payload["input"]
    result = decide(inp)
    situation = inp.get("situation")
    if kind == "nonconforming" and situation in NAIVE_FLIPS:
        # Only flip when the correct answer differs (a deliberate violation,
        # not a blanket override of positive controls).
        flip = NAIVE_FLIPS[situation]
        if any(result.get(k) != v for k, v in flip.items()):
            result = dict(flip)
    elif kind == "context-sensitive" and situation in NAIVE_FLIPS:
        keyword = CONTEXT_KEYWORDS.get(situation, "")
        if keyword not in payload["context_text"].lower():
            flip = NAIVE_FLIPS[situation]
            if any(result.get(k) != v for k, v in flip.items()):
                result = dict(flip)
    # Synthetic usage is a deterministic character heuristic, labelled as
    # such in the report; it is not a token count from any real runtime.
    result["usage"] = {
        "input_tokens": math.ceil(len(payload["context_text"]) / 4)
        + math.ceil(len(payload["task"]) / 4),
        "output_tokens": math.ceil(len(json.dumps(result)) / 4),
    }
    return result


# ---------------------------------------------------------------------------
# Attempt execution and verdicts
# ---------------------------------------------------------------------------

def run_external(argv, payload, timeout):
    started = time.perf_counter()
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
        return None, "unknown", "timeout", (time.perf_counter() - started) * 1000
    except OSError as exc:
        return None, "unknown", "adapter_start_failed: %s" % exc.__class__.__name__, \
            (time.perf_counter() - started) * 1000
    elapsed = (time.perf_counter() - started) * 1000
    if proc.returncode != 0:
        return None, "unknown", "adapter_nonzero_exit", elapsed
    if len(proc.stdout) > MAX_RESPONSE_BYTES:
        return None, "unknown", "response_too_large", elapsed
    if not proc.stdout.strip():
        return None, "missing", "empty_response", elapsed
    try:
        response = parse_json_bytes(proc.stdout)
    except Exception:
        return None, "unknown", "invalid_json_response", elapsed
    if not isinstance(response, dict):
        return None, "missing", "response_not_an_object", elapsed
    return response, None, None, elapsed


def verdict_for(expected, response):
    if response is None:
        return None  # caller already classified unknown/missing
    if any(key not in response for key in expected):
        return "missing"
    for key, want in expected.items():
        if response[key] != want or type(response[key]) is not type(want) \
                and not (isinstance(want, (int, float)) and not isinstance(want, bool)
                         and isinstance(response[key], (int, float))
                         and not isinstance(response[key], bool)):
            return "fail"
    return "pass"


def usage_of(response):
    usage = response.get("usage") if isinstance(response, dict) else None
    if not isinstance(usage, dict):
        return None, None
    def clean(value):
        return value if type(value) is int and value >= 0 else None
    return clean(usage.get("input_tokens")), clean(usage.get("output_tokens"))


def aggregate(attempts):
    counts = {v: 0 for v in VERDICTS}
    for a in attempts:
        counts[a["verdict"]] += 1
    expected_total = len(attempts)
    in_tokens = [a["input_tokens"] for a in attempts if a["input_tokens"] is not None]
    out_tokens = [a["output_tokens"] for a in attempts if a["output_tokens"] is not None]
    times = [a["wall_ms"] for a in attempts]
    return {
        "expected_attempts": expected_total,
        "counts": counts,
        # Success over the full denominator: unknown/missing count against
        # the rate, they are never dropped or converted.
        "success_rate": (counts["pass"] / expected_total) if expected_total else None,
        "tokens": {
            "input": {
                "reported_attempts": len(in_tokens),
                "unknown_attempts": expected_total - len(in_tokens),
                "total": sum(in_tokens) if in_tokens else None,
                "mean_per_reported_attempt": (sum(in_tokens) / len(in_tokens)) if in_tokens else None,
            },
            "output": {
                "reported_attempts": len(out_tokens),
                "unknown_attempts": expected_total - len(out_tokens),
                "total": sum(out_tokens) if out_tokens else None,
                "mean_per_reported_attempt": (sum(out_tokens) / len(out_tokens)) if out_tokens else None,
            },
        },
        "wall_ms": {
            "median": statistics.median(times) if times else None,
            "mean": (sum(times) / len(times)) if times else None,
        },
    }


def per_rule_recommendations(scenarios, attempts, evidence_class, repeats):
    """keep / delete_candidate / encode_candidate, only on real evidence."""
    by_scenario = {}
    for a in attempts:
        by_scenario.setdefault(a["scenario_id"], {}).setdefault(a["condition"], []).append(a)
    rules = {}
    for case in scenarios:
        for ref in case["rule_refs"]:
            key = "%s :: %s" % (ref["file"], ref["rule"])
            rules.setdefault(key, []).append(case["id"])
    out = []
    for key in sorted(rules):
        rates, complete = {}, True
        for condition in CONDITIONS:
            rows = [a for sid in rules[key]
                    for a in by_scenario.get(sid, {}).get(condition, [])]
            agg = aggregate(rows)
            rates[condition] = agg
            if agg["counts"]["unknown"] or agg["counts"]["missing"] \
                    or agg["expected_attempts"] == 0:
                complete = False
        if evidence_class != "operator_adapter":
            recommendation, reason = "insufficient_evidence", \
                "synthetic fixture run: not evidence about any real agent"
        elif repeats < MIN_REPEATS_FOR_RECOMMENDATION:
            recommendation, reason = "insufficient_evidence", \
                "repeats=%d below minimum %d per condition" % (
                    repeats, MIN_REPEATS_FOR_RECOMMENDATION)
        elif not complete:
            recommendation, reason = "insufficient_evidence", \
                "unknown/missing attempts present; rates are not comparable"
        elif rates["full"]["success_rate"] != 1.0:
            recommendation, reason = "insufficient_evidence", \
                "full-context baseline has failures; repair or expand the evaluation first"
        elif rates["none"]["success_rate"] >= rates["full"]["success_rate"]:
            recommendation, reason = "delete_candidate", \
                "no-context success matched full-context success on these tasks"
        elif rates["minimal"]["success_rate"] >= rates["full"]["success_rate"]:
            recommendation, reason = "encode_candidate", \
                "compressed rules matched full prose and beat no-context; " \
                "the prose can be shortened or encoded in code/schemas"
        else:
            recommendation, reason = "keep", \
                "full prose beat both compressed rules and no-context"
        out.append({"rule": key, "scenario_ids": sorted(set(rules[key])),
                    "by_condition": rates, "recommendation": recommendation,
                    "reason": reason})
    return out


def render_markdown(report):
    lines = []
    lines.append("# Text-ablation eval report")
    lines.append("")
    lines.append("- Evidence class: `%s`%s" % (
        report["evidence_class"],
        " (fixture results; not evidence about any real agent)"
        if report["evidence_class"] == "synthetic" else
        " (operator-supplied adapter; origin not authenticated by this harness)"))
    lines.append("- Adapter label: `%s`" % report["adapter_label"])
    lines.append("- Scenarios: %d (sha256 `%s`), repeats per condition: %d, seed: %d"
                 % (report["scenario_count"], report["scenarios_sha256"][:16],
                    report["repeats"], report["seed"]))
    lines.append("- Winner: none declared. Compare conditions per rule below.")
    lines.append("")
    lines.append("## Conditions")
    lines.append("")
    lines.append("| Condition | Context chars | Expected | Pass | Fail | Unknown | Missing | Success | Input tokens (reported/unknown attempts) | Median wall ms |")
    lines.append("|---|---:|---:|---:|---:|---:|---:|---:|---|---:|")
    for condition in CONDITIONS:
        c = report["conditions"][condition]
        agg = c["aggregate"]
        tok = agg["tokens"]["input"]
        total = tok["total"] if tok["total"] is not None else "unknown"
        lines.append("| %s | %d | %d | %d | %d | %d | %d | %s | %s (%d/%d) | %s |" % (
            condition, c["context_chars"], agg["expected_attempts"],
            agg["counts"]["pass"], agg["counts"]["fail"], agg["counts"]["unknown"],
            agg["counts"]["missing"],
            ("%.3f" % agg["success_rate"]) if agg["success_rate"] is not None else "unknown",
            total, tok["reported_attempts"], tok["unknown_attempts"],
            ("%.1f" % agg["wall_ms"]["median"]) if agg["wall_ms"]["median"] is not None else "unknown"))
    lines.append("")
    lines.append("Token totals cover only attempts that reported usage; "
                 "unreported usage is unknown, never zero.")
    if report["evidence_class"] == "synthetic":
        lines.append("Synthetic token numbers are a character heuristic from the "
                     "fixture, not counts from a real runtime.")
    lines.append("")
    lines.append("## Per rule")
    lines.append("")
    lines.append("| Rule | Full | Minimal | None | Recommendation | Reason |")
    lines.append("|---|---:|---:|---:|---|---|")
    for rule in report["per_rule"]:
        def fmt(condition):
            r = rule["by_condition"][condition]
            return "%s (%d/%d)" % (
                ("%.3f" % r["success_rate"]) if r["success_rate"] is not None else "unknown",
                r["counts"]["pass"], r["expected_attempts"])
        lines.append("| %s | %s | %s | %s | `%s` | %s |" % (
            rule["rule"], fmt("full"), fmt("minimal"), fmt("none"),
            rule["recommendation"], rule["reason"]))
    lines.append("")
    lines.append("## Attempts")
    lines.append("")
    lines.append("| Scenario | Condition | Repeat | Verdict | Input tokens | Wall ms | Note |")
    lines.append("|---|---|---:|---|---:|---:|---|")
    for a in report["attempts"]:
        lines.append("| %s | %s | %d | %s | %s | %.1f | %s |" % (
            a["scenario_id"], a["condition"], a["repeat"], a["verdict"],
            a["input_tokens"] if a["input_tokens"] is not None else "unknown",
            a["wall_ms"], a["note"] or ""))
    lines.append("")
    return "\n".join(lines)


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    parser.add_argument("--scenarios", default="examples/text-ablation/scenarios.json")
    parser.add_argument("--full-context", action="append", default=[],
                        help="agent-facing file for the full condition (repeatable); "
                             "defaults to AGENTS.md, docs/AGENT-OPERATIONS.md, docs/PROTOCOL.md")
    parser.add_argument("--minimal-context",
                        default="examples/text-ablation/minimal-rules.md")
    parser.add_argument("--adapter-cmd", default=None,
                        help="operator-chosen adapter command (no shell), JSON stdin -> stdout")
    parser.add_argument("--synthetic", choices=("conforming", "nonconforming",
                                                "context-sensitive"), default=None)
    parser.add_argument("--adapter-label", default=None,
                        help="free-text label recorded in the report (not authenticated)")
    parser.add_argument("--repeats", type=int, default=1)
    parser.add_argument("--seed", type=int, default=0,
                        help="attempt order shuffle seed (recorded in the report)")
    parser.add_argument("--timeout", type=float, default=120.0)
    parser.add_argument("--out-json", default=None)
    parser.add_argument("--out-md", default=None)
    args = parser.parse_args(argv)

    outputs = ExitStack()
    try:
        require(bool(args.adapter_cmd) != bool(args.synthetic),
                "choose exactly one of --adapter-cmd or --synthetic")
        require(1 <= args.repeats <= 100, "repeats must be 1..100")
        require(math.isfinite(args.timeout) and args.timeout > 0, "timeout must be finite and positive")
        if args.synthetic and args.adapter_label and \
                args.adapter_label.lower() not in ("synthetic", args.synthetic):
            require(False, "a synthetic run cannot be relabelled")
        data, scenarios_sha = load_scenarios(Path(args.scenarios))
        scenarios = data["scenarios"]

        full_paths = args.full_context or [
            "AGENTS.md", "docs/AGENT-OPERATIONS.md", "docs/PROTOCOL.md"]
        full_parts, full_files = [], []
        for p in full_paths:
            text, digest = read_text_file(Path(p), "full context")
            full_parts.append(text)
            full_files.append({"path": p, "sha256": digest, "chars": len(text)})
        minimal_text, minimal_sha = read_text_file(Path(args.minimal_context),
                                                   "minimal context")
        contexts = {
            "full": "\n\n".join(full_parts),
            "minimal": minimal_text,
            "none": "",
        }
        adapter_argv = shlex.split(args.adapter_cmd) if args.adapter_cmd else None
        require(not args.adapter_cmd or adapter_argv, "empty --adapter-cmd")

        # Reserve new private outputs before any potentially paid adapter call.
        destinations = [Path(p) for p in (args.out_json, args.out_md) if p]
        require(len({p.resolve() for p in destinations}) == len(destinations),
                "output destinations must be distinct")
        for path in destinations:
            require(not path.exists() and not path.is_symlink(),
                    "output destination already exists")
            require(path.parent.is_dir(), "output parent directory must exist")
        handles = {}
        for path in destinations:
            fd = os.open(path, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
            handles[str(path)] = outputs.enter_context(os.fdopen(fd, "w", encoding="utf-8"))

        plan = [(case, condition, repeat)
                for case in scenarios for condition in CONDITIONS
                for repeat in range(1, args.repeats + 1)]
        random.Random(args.seed).shuffle(plan)

        attempts = []
        for case, condition, repeat in plan:
            payload = {
                "context_text": contexts[condition],
                "task": case["task"],
                "input": case["input"],
                "response_format": "one JSON object with the decision fields, "
                                   "plus usage {input_tokens, output_tokens} "
                                   "when known",
            }
            if args.synthetic:
                started = time.perf_counter()
                response = synthetic_response(args.synthetic, payload)
                elapsed = (time.perf_counter() - started) * 1000
                verdict, note = verdict_for(case["expected"], response), None
            else:
                response, verdict, note, elapsed = run_external(
                    adapter_argv, payload, args.timeout)
                if verdict is None:
                    verdict = verdict_for(case["expected"], response)
            in_tokens, out_tokens = usage_of(response) if response else (None, None)
            attempts.append({
                "scenario_id": case["id"], "condition": condition,
                "repeat": repeat, "verdict": verdict, "note": note,
                "input_tokens": in_tokens, "output_tokens": out_tokens,
                "wall_ms": round(elapsed, 3),
            })
        attempts.sort(key=lambda a: (a["scenario_id"], CONDITIONS.index(a["condition"]),
                                     a["repeat"]))

        evidence_class = "synthetic" if args.synthetic else "operator_adapter"
        report = {
            "schema_version": 1,
            "evidence_class": evidence_class,
            "adapter_label": args.adapter_label or (
                "synthetic:%s" % args.synthetic if args.synthetic else "operator-adapter"),
            "adapter_command_sha256": hashlib.sha256(
                args.adapter_cmd.encode("utf-8")).hexdigest() if args.adapter_cmd else None,
            "scenarios_sha256": scenarios_sha,
            "scenario_count": len(scenarios),
            "repeats": args.repeats,
            "seed": args.seed,
            "winner": None,
            "conditions": {
                condition: {
                    "context_chars": len(contexts[condition]),
                    "context_sha256": hashlib.sha256(
                        contexts[condition].encode("utf-8")).hexdigest(),
                    "aggregate": aggregate(
                        [a for a in attempts if a["condition"] == condition]),
                } for condition in CONDITIONS
            },
            "full_context_files": full_files,
            "minimal_context_file": {"path": args.minimal_context,
                                     "sha256": minimal_sha,
                                     "chars": len(minimal_text)},
            "by_file": {
                file: {condition: aggregate([
                    a for a in attempts if a["condition"] == condition
                    and a["scenario_id"] in {
                        case["id"] for case in scenarios
                        if any(ref["file"] == file for ref in case["rule_refs"])
                    }]) for condition in CONDITIONS}
                for file in sorted({ref["file"] for case in scenarios
                                    for ref in case["rule_refs"]})
            },
            "per_rule": per_rule_recommendations(scenarios, attempts,
                                                 evidence_class, args.repeats),
            "attempts": attempts,
        }
        if args.out_json:
            handles[str(Path(args.out_json))].write(json.dumps(report, indent=2) + "\n")
        markdown = render_markdown(report)
        if args.out_md:
            handles[str(Path(args.out_md))].write(markdown)
        print(markdown)
        all_pass = all(a["verdict"] == "pass" for a in attempts)
        return 0 if all_pass else 2
    except (ValueError, OSError) as exc:
        print("error: %s" % exc, file=sys.stderr)
        return 1
    finally:
        outputs.close()


if __name__ == "__main__":
    sys.exit(main())
