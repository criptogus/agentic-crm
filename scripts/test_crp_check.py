#!/usr/bin/env python3
"""Tests for scripts/crp_check.py. Standard library only.

The shipped protocol examples must pass; each mutation below breaks exactly
one CRP rule and must fail that rule's check. Run:
    python3 scripts/test_crp_check.py
"""
import copy
import json
import pathlib
import sys

sys.path.insert(0, str(pathlib.Path(__file__).resolve().parent))
from crp_check import canonical_hash, check_cycle  # noqa: E402

ROOT = pathlib.Path(__file__).resolve().parents[1]
DELIVERED = json.loads((ROOT / "examples/protocol/cycle-delivered.json").read_text())
UNKNOWN = json.loads((ROOT / "examples/protocol/cycle-unknown.json").read_text())

passed = failed = 0


def expect(name, cycle, rule=None):
    """rule=None means every check passes; otherwise that rule must fail."""
    global passed, failed
    results = check_cycle(cycle)
    if rule is None:
        ok = all(item[1] for item in results)
        detail = [item for item in results if not item[1]]
    else:
        ok = any(item[0] == rule and not item[1] for item in results)
        detail = results
    print(f"{'PASS' if ok else 'FAIL'} {name}")
    if ok:
        passed += 1
    else:
        failed += 1
        print(f"  {detail}")


def mutated(base, fn):
    cycle = copy.deepcopy(base)
    fn(cycle)
    return cycle


expect("shipped delivered example passes", DELIVERED)
expect("shipped unknown example passes", UNKNOWN)

expect("paraphrased quote fails CRP-2", mutated(
    DELIVERED, lambda c: c["commitment"].update(quote="send the timeline soon")), "CRP-2")
expect("empty quote fails CRP-2", mutated(
    DELIVERED, lambda c: c["commitment"].update(quote="")), "CRP-2")
expect("body edited after approval fails CRP-1", mutated(
    DELIVERED, lambda c: c["action"]["payload"].update(body="changed")), "CRP-1")
expect("recipient edited after approval fails CRP-1", mutated(
    DELIVERED, lambda c: c["action"]["payload"].update(to="other@example.test")), "CRP-1")
expect("approval for a different hash fails CRP-5/6", mutated(
    DELIVERED, lambda c: c["approval"].update(payload_hash="0" * 64)), "CRP-5/6")
expect("rejected decision fails CRP-5/6", mutated(
    DELIVERED, lambda c: c["approval"].update(decision="rejected")), "CRP-5/6")
expect("expired approval at dispatch fails CRP-5-expiry", mutated(
    DELIVERED, lambda c: c["dispatch"].update(opened_at="2027-01-06T09:05:00Z")),
    "CRP-5-expiry")
expect("planner approving own action fails CRP-14", mutated(
    DELIVERED, lambda c: c["approval"].update(actor=c["action"]["planned_by"])), "CRP-14")
expect("agent identity as owner approver fails CRP-14", mutated(
    DELIVERED, lambda c: c["approval"].update(actor="agent:other")), "CRP-14")
expect("rule basis without rule_ref fails CRP-7", mutated(
    DELIVERED, lambda c: c["approval"].update(basis="rule", rule_ref=None)), "CRP-7")
expect("relayed basis without note fails CRP-10", mutated(
    DELIVERED, lambda c: c["approval"].update(basis="relayed")), "CRP-10")
expect("replay re-authorizing a send fails CRP-11", mutated(
    DELIVERED,
    lambda c: c["dispatch"]["replay_example"]["same_idempotency_key_returns"].update(
        send_authorized=True)), "CRP-11")
expect("unknown closing commitment as kept fails CRP-18", mutated(
    UNKNOWN, lambda c: c["commitment"].update(status="kept")), "CRP-18")
expect("unknown without detail fails CRP-18", mutated(
    UNKNOWN, lambda c: c["receipt"].update(detail=None)), "CRP-18")
expect("unknown without refused replacement fails CRP-17", mutated(
    UNKNOWN, lambda c: c.pop("blocked_next_step")), "CRP-17")
expect("invented outcome fails CRP-16", mutated(
    DELIVERED, lambda c: c["receipt"].update(outcome="probably_sent")), "CRP-16")
expect("broken receipt reference fails refs", mutated(
    DELIVERED, lambda c: c["receipt"].update(dispatch_id="dsp_other")), "refs")
expect("fabricated zero for unknown metric fails CRP-21", mutated(
    DELIVERED, lambda c: c.update(metrics=[
        {"name": "kept_rate", "status": "unknown", "value": 0, "reason": "no data"}])),
    "CRP-21")
expect("unknown metric with null value passes", mutated(
    DELIVERED, lambda c: c.update(metrics=[
        {"name": "kept_rate", "status": "unknown", "value": None, "reason": "no data"}])))
expect("verified empty zero passes", mutated(
    DELIVERED, lambda c: c.update(metrics=[
        {"name": "open", "status": "verified_empty", "value": 0}])))
expect("missed run reported healthy fails CRP-22", mutated(
    DELIVERED, lambda c: c.update(periodic_output={
        "missed": True, "monitoring_status": "healthy"})), "CRP-22")
expect("missed run with alert route passes", mutated(
    DELIVERED, lambda c: c.update(periodic_output={
        "missed": True, "alert_route": "owner-chat",
        "monitoring_status": "alerted"})))
expect("hash is stable under key order", mutated(
    DELIVERED,
    lambda c: c["action"].update(payload=dict(reversed(
        list(c["action"]["payload"].items()))))))
assert canonical_hash({"b": 1, "a": 2}) == canonical_hash({"a": 2, "b": 1})

for value in (None, "bad", "2026-01-08T10:00:00"):
    expect("invalid/missing/naive timestamps fail", mutated(DELIVERED,
        lambda c: (c["approval"].update(expires_at=value), c["dispatch"].update(opened_at=value))), "CRP-5-expiry")
expect("expiry boundary fails", mutated(DELIVERED,
    lambda c: c["dispatch"].update(opened_at=c["approval"]["expires_at"])), "CRP-5-expiry")
for value in (False, float("nan"), float("inf")):
    expect("non-finite or boolean metric fails", mutated(DELIVERED,
        lambda c: c.update(metrics=[{"name":"test", "status":"measured", "value":value}])), "CRP-21")
expect("unknown metric status fails", mutated(DELIVERED,
    lambda c: c.update(metrics=[{"name":"test", "status":"invented", "value":1}])), "CRP-21")
for value in ([], None, "bad", 1):
    expect("malformed cycle fails", value, "shape")
    expect("malformed nested record fails", mutated(DELIVERED,
        lambda c: c.update(approval=value)), "shape")
expect("non-boolean reconciliation flag fails", mutated(UNKNOWN,
    lambda c: c["blocked_next_step"].update(reconciliation_required="false")), "CRP-17")
expect("missing identities fail", mutated(DELIVERED,
    lambda c: (c["source"].pop("id"), c["commitment"].pop("source_id"))), "refs")

print(f"test_crp_check: {passed} passed, {failed} failed")
sys.exit(1 if failed else 0)
