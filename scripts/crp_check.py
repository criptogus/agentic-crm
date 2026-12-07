#!/usr/bin/env python3
"""Mechanical checks for Commitment & Receipt Protocol (CRP) cycle records.

This replaces prose re-reading with executable validation for the CRP rules
that can be decided from a record alone (docs/PROTOCOL.md):

- CRP-2   commitment quote is an exact, non-empty substring of the source body
- CRP-1/5/6 payload_hash recomputes from the canonical payload; the approval
          names that exact hash, is approved, and had not expired at dispatch
- CRP-7   rule-basis approvals name the rule; CRP-10 relayed approvals are
          labelled as relayed
- CRP-11  a dispatch replay never re-authorizes a send
- CRP-14  the planner never approves its own action; an owner-basis approval
          is never recorded by an agent identity
- CRP-16/17/18 receipt outcome is delivered/failed/unknown; failed and
          unknown carry a reason/detail, never close a commitment as kept,
          and an unknown outcome records that replacement dispatch is refused
          pending reconciliation
- CRP-21  a metric reported as unknown/unavailable has a null value, never a
          fabricated zero (a verified empty result may report zero)
- CRP-22  a missed required periodic output is never reported as healthy:
          it needs an alert route, or monitoring explicitly not configured

Usage: python3 scripts/crp_check.py FILE [FILE ...]
Each file is one cycle JSON object (see examples/protocol/). Exit 0 when
every check passes, 2 when any check fails, 1 on usage/parse errors.
Standard library only; reads files, executes nothing from them.
"""
import hashlib
import json
import math
import re
import sys
from datetime import datetime, timezone


def canonical_hash(payload):
    canonical = json.dumps(
        payload, sort_keys=True, separators=(",", ":"), ensure_ascii=False
    )
    return hashlib.sha256(canonical.encode("utf-8")).hexdigest()


def parse_time(value):
    if not isinstance(value, str):
        return None
    if not re.fullmatch(r"\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:\d{2})", value):
        return None
    try:
        return datetime.fromisoformat(value.replace("Z", "+00:00")).astimezone(timezone.utc)
    except (ValueError, OverflowError):
        return None


def check_cycle(cycle):
    """Return a list of (rule, ok, detail) for one cycle record."""
    results = []

    def add(rule, ok, detail):
        results.append((rule, bool(ok), detail))

    if not isinstance(cycle, dict):
        return [("shape", False, "cycle must be an object")]
    objects = ("source", "commitment", "action", "approval", "dispatch", "receipt")
    if any(not isinstance(cycle.get(k), dict) for k in objects):
        return [("shape", False, "cycle requires object records")]
    for key in ("blocked_next_step", "periodic_output"):
        if key in cycle and not isinstance(cycle[key], dict):
            return [("shape", False, "optional record must be an object")]
    metrics = cycle.get("metrics", [])
    if not isinstance(metrics, list) or any(not isinstance(m, dict) for m in metrics):
        return [("shape", False, "metrics must be a list of objects")]
    replay = cycle["dispatch"].get("replay_example", {})
    if not isinstance(replay, dict) or not isinstance(replay.get("same_idempotency_key_returns", {}), dict):
        return [("shape", False, "replay records must be objects")]
    if not isinstance(cycle["action"].get("commitment_ids"), list):
        return [("shape", False, "commitment_ids must be an array")]
    source = cycle.get("source") or {}
    commitment = cycle.get("commitment") or {}
    action = cycle.get("action") or {}
    approval = cycle.get("approval") or {}
    dispatch = cycle.get("dispatch") or {}
    receipt = cycle.get("receipt") or {}

    # Reference integrity: the chain must point at itself.
    add("refs", all(isinstance(cycle[k].get("id"), str) and cycle[k]["id"].strip() for k in objects)
        and commitment.get("source_id") == source.get("id")
        and action.get("id") is not None
        and approval.get("action_id") == action.get("id")
        and dispatch.get("action_id") == action.get("id")
        and receipt.get("dispatch_id") == dispatch.get("id")
        and commitment.get("id") in (action.get("commitment_ids") or []),
        "source/commitment/action/approval/dispatch/receipt ids link up")

    # CRP-2: exact quote.
    quote = commitment.get("quote")
    body = source.get("body")
    add("CRP-2", isinstance(quote, str) and bool(quote.strip())
        and isinstance(body, str) and quote in body,
        "quote is an exact non-empty substring of the source body")

    # CRP-1/5/6: hash binding.
    payload = action.get("payload")
    digest = canonical_hash(payload) if isinstance(payload, dict) else None
    add("CRP-1", digest is not None and digest == action.get("payload_hash"),
        "payload_hash recomputes from the canonical payload")
    add("CRP-5/6", approval.get("payload_hash") == action.get("payload_hash")
        and approval.get("decision") == "approved",
        "approval names the exact current payload_hash and approves it")
    expires = parse_time(approval.get("expires_at"))
    opened = parse_time(dispatch.get("opened_at"))
    add("CRP-5-expiry", expires is not None and opened is not None and opened < expires,
        "timezone-aware approval expiry is strictly after dispatch")

    # CRP-7/10: basis labelling.
    basis = approval.get("basis")
    if basis == "rule":
        add("CRP-7", bool(approval.get("rule_ref")),
            "rule-basis approval names the rule")
    elif basis == "relayed":
        add("CRP-10", bool(approval.get("note")),
            "relayed approval is labelled and carries its note")
    else:
        add("CRP-7/10", basis == "owner",
            "approval basis is owner, rule (with rule_ref) or relayed (labelled)")

    # CRP-14: separation of duties.
    actor = approval.get("actor") or ""
    add("CRP-14", isinstance(actor, str) and bool(actor.strip())
        and isinstance(action.get("planned_by"), str) and bool(action["planned_by"].strip())
        and actor != action.get("planned_by")
        and not (basis == "owner" and actor.startswith("agent:")),
        "planner does not approve its own action; owner approval is not an agent")

    # CRP-11: replay never re-authorizes.
    replay = (dispatch.get("replay_example") or {}).get(
        "same_idempotency_key_returns") or {}
    if replay:
        add("CRP-11", replay.get("send_authorized") is False
            and replay.get("id") == dispatch.get("id"),
            "dispatch replay returns the original dispatch, send_authorized false")
    add("CRP-11-single", dispatch.get("send_authorized") is True
        and bool(dispatch.get("idempotency_key")),
        "the single dispatch is authorized once, under an idempotency key")

    # CRP-16/17/18: receipt honesty.
    outcome = receipt.get("outcome")
    add("CRP-16", outcome in ("delivered", "failed", "unknown")
        and bool(receipt.get("evidence_level")),
        "exactly one receipt, outcome delivered/failed/unknown, evidence_level stated")
    if outcome in ("failed", "unknown"):
        add("CRP-18", bool(receipt.get("detail"))
            and commitment.get("status") != "kept",
            "failed/unknown carries a reason and never closes the commitment as kept")
    if outcome == "unknown":
        blocked = cycle.get("blocked_next_step") or {}
        add("CRP-17", blocked.get("replacement_dispatch") == "refused"
            and isinstance(blocked.get("reconciliation_required"), str)
            and bool(blocked["reconciliation_required"].strip()),
            "unknown refuses replacement dispatch until reconciliation is recorded")
    if outcome == "delivered" and commitment.get("status") == "kept":
        add("CRP-18-kept", bool(commitment.get("status_reason")),
            "kept closure records its reason")

    # CRP-21: numbers are never invented (checked when metrics are present).
    for metric in cycle.get("metrics") or []:
        status = metric.get("status")
        if status in ("unknown", "unavailable"):
            add("CRP-21", metric.get("value") is None and bool(metric.get("reason")),
                f"metric {metric.get('name')!r} unknown/unavailable has null value, not zero")
        elif status == "verified_empty":
            add("CRP-21", type(metric.get("value")) in (int, float) and metric.get("value") == 0,
                f"metric {metric.get('name')!r} verified empty may report zero")
        else:
            add("CRP-21", status in ("measured", "verified") and type(metric.get("value")) in (int, float)
                and math.isfinite(metric["value"]),
                f"metric {metric.get('name')!r} measured value is numeric")

    # CRP-22: failure is never hidden (checked when a periodic output is present).
    periodic = cycle.get("periodic_output")
    if periodic is not None:
        if periodic.get("missed"):
            add("CRP-22", bool(periodic.get("alert_route"))
                or periodic.get("monitoring_status") == "not_configured",
                "missed run has an alert route or monitoring reported not configured")
            add("CRP-22-healthy", periodic.get("monitoring_status") != "healthy",
                "missed run is never reported as healthy")
        else:
            add("CRP-22", bool(periodic.get("produced_at")),
                "periodic output records when it was produced")

    return results


def main(argv):
    if not argv:
        print(__doc__.splitlines()[0])
        print("usage: crp_check.py FILE [FILE ...]", file=sys.stderr)
        return 1
    failures = 0
    for path in argv:
        try:
            with open(path, encoding="utf-8") as handle:
                cycle = json.load(handle)
        except (OSError, ValueError) as error:
            print(f"{path}: ERROR {error}")
            return 1
        for rule, ok, detail in check_cycle(cycle):
            print(f"{path}: {'PASS' if ok else 'FAIL'} {rule} {detail}")
            failures += 0 if ok else 1
    print(f"crp_check: {failures} failure(s) across {len(argv)} file(s)")
    return 2 if failures else 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
