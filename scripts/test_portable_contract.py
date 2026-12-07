#!/usr/bin/env python3
"""Tests for scripts/portable_contract.py (portable contract v1).

Standalone, standard library only:

    python3 scripts/test_portable_contract.py

Covers the v2 -> bundle -> v2 round-trip (semantic equality modulo declared
credential redactions), unknown-field preservation, explicit missing
sections, and negative cases: tampered hash, tampered count, broken
reference, absent canonical section, invented zero for a missing section,
and a credential field smuggled into a bundle. Also validates the shipped
fictional example bundle when it is present next to this script.
"""

import copy
import importlib.util
import json
import os
import sys

HERE = os.path.dirname(os.path.abspath(__file__))
spec = importlib.util.spec_from_file_location(
    "portable_contract", os.path.join(HERE, "portable_contract.py")
)
pc = importlib.util.module_from_spec(spec)
spec.loader.exec_module(pc)

PASSED = []
FAILED = []


def check(name, condition, detail=""):
    if condition:
        PASSED.append(name)
        print(f"ok   {name}")
    else:
        FAILED.append(name)
        print(f"FAIL {name} {detail}")


def fictional_v2():
    """A fictional agentic-crm/v2 export, including a lease token that must
    be redacted and unknown fields that must survive the round-trip."""
    return {
        "schema": "agentic-crm/v2",
        "exported_at": "2026-01-04T00:00:00Z",
        "note": "Record export only (fictional test fixture).",
        "future_top_level_field": {"kept": True},
        "deals": [
            {
                "id": "deal-1",
                "title": "Example project",
                "stage": "proposal",
                "currency": "USD",
                "entity_id": "native:example-company",
                "contact_ids": ["native:example-contact"],
                "version": 2,
                "future_deal_field": "kept",
            }
        ],
        "sources": [
            {
                "id": "source-1",
                "kind": "meeting",
                "external_ref": "example-meetings:1",
                "opportunity_id": "deal-1",
                "entity_ids": ["native:example-contact"],
                "occurred_at": "2026-01-02T09:00:00Z",
                "revision": "rev-1",
                "bytes": 42,
                "actor": "agent-example",
                "visibility": "internal",
                "created_at": "2026-01-02T10:00:00Z",
                "text": "Please send the summary by Friday.",
            }
        ],
        "commitments": [
            {
                "id": "commitment-1",
                "opportunity_id": "deal-1",
                "source_id": "source-1",
                "owner": "owner",
                "description": "Send the summary by Friday",
                "confidence": 0.9,
                "evidence": [
                    {
                        "kind": "source",
                        "id": "source-1",
                        "revision": "rev-1",
                        "quote": "Please send the summary by Friday.",
                    }
                ],
                "state": "fulfilled",
                "fulfilled_by_action": "action-1",
                "version": 2,
                "actor": "agent-example",
                "created_at": "2026-01-02T10:05:00Z",
                "updated_at": "2026-01-03T09:05:30Z",
                "epistemic_status": "confirmed",
            }
        ],
        "actions": [
            {
                "id": "action-1",
                "payload": {
                    "opportunity_id": "deal-1",
                    "commitment_id": "commitment-1",
                    "channel": "email",
                    "recipient": "contact@example.test",
                    "subject": "Summary",
                    "body": "Here is the summary.",
                },
                "payload_hash": "a" * 64,
                "state": "sent",
                "needs_approval": True,
                "approval": {
                    "actor": "owner",
                    "decision": "approved",
                    "authority": "owner",
                    "at": "2026-01-03T09:00:00Z",
                },
                "attempts": [
                    {
                        "actor": "agent-example",
                        "token_sha256": "b" * 64,
                        "started_at": "2026-01-03T09:05:00Z",
                        "outcome": "sent",
                        "receipt_ref": "example-provider:message-1",
                        "recorded_at": "2026-01-03T09:05:30Z",
                    }
                ],
                "lease_owner": "agent-example",
                "lease_token": "fictional-lease-token-must-not-export",
                "actor": "agent-example",
                "created_at": "2026-01-02T11:00:00Z",
                "updated_at": "2026-01-03T09:05:30Z",
            }
        ],
        "insights": [],
        "signals": [],
        "native_tasks": [
            {
                "id": "task-1",
                "title": "Prepare the summary",
                "state": "done",
                "owner": "owner",
                "kind": "follow_up",
                "opportunity_id": "deal-1",
                "completed_at": "2026-01-03T09:05:30Z",
                "evidence_ref": "example-provider:message-1",
            }
        ],
    }


def strip_redacted(value):
    """Remove credential fields the contract declares as redacted."""
    if isinstance(value, dict):
        return {
            k: strip_redacted(v)
            for k, v in value.items()
            if k.lower() not in pc.FORBIDDEN_FIELDS
        }
    if isinstance(value, list):
        return [strip_redacted(v) for v in value]
    return value


def main():
    v2 = fictional_v2()
    bundle = pc.convert_v2(copy.deepcopy(v2), created_at="2026-01-04T00:00:00Z")

    errors, warnings = pc.validate_bundle(bundle)
    check("converted bundle validates", errors == [], str(errors))
    check("no warnings on converted bundle", warnings == [], str(warnings))

    manifest = bundle["manifest"]
    check("completeness is partial", manifest["completeness"] == "partial")
    check(
        "missing sections are exactly the ones v2 cannot supply",
        sorted(manifest["missing_sections"]) == sorted(pc.V2_MISSING),
        str(manifest["missing_sections"]),
    )
    check(
        "missing sections use null count/hash, never invented zeros",
        all(
            manifest["sections"][name]["count"] is None
            and manifest["sections"][name]["sha256"] is None
            and bundle["sections"][name]["status"] == "missing"
            and bundle["sections"][name].get("reason")
            for name in pc.V2_MISSING
        ),
    )
    check(
        "verified empty sections keep a real zero count",
        manifest["sections"]["insights"]["count"] == 0
        and manifest["sections"]["signals"]["count"] == 0,
    )
    check(
        "approvals and receipts derived from actions",
        manifest["sections"]["approvals"]["count"] == 1
        and manifest["sections"]["receipts"]["count"] == 1
        and bundle["sections"]["receipts"]["records"][0]["receipt_ref"]
        == "example-provider:message-1",
    )
    serialized = json.dumps(bundle)
    sections_serialized = json.dumps(bundle["sections"])
    check(
        "lease token and token digest never reach the bundle records",
        "fictional-lease-token-must-not-export" not in serialized
        and "lease_token" not in sections_serialized
        and "token_sha256" not in sections_serialized,
    )
    check(
        "redactions are declared in the manifest",
        {r["field"] for r in manifest["redactions"]}
        == {"lease_token", "attempts[0].token_sha256"},
        str(manifest["redactions"]),
    )
    check(
        "unknown fields preserved in the bundle",
        bundle["sections"]["opportunities"]["records"][0]["future_deal_field"] == "kept"
        and bundle["extensions"]["source_export"]["extra"]["future_top_level_field"]
        == {"kept": True},
    )

    # Round-trip: v2 -> bundle -> v2, semantic equality modulo redactions.
    back, _ = pc.import_to_v2(copy.deepcopy(bundle))
    check(
        "round-trip v2 -> bundle -> v2 is semantically equal modulo redactions",
        back == strip_redacted(v2),
        json.dumps({"back": back, "expected": strip_redacted(v2)}, sort_keys=True)[:800],
    )

    # Round-trip the other way for a bundle with non-v2 sections: they must
    # survive bundle -> v2 -> bundle under portable_extensions.
    full = copy.deepcopy(bundle)
    full["sections"]["events"] = {
        "status": "present",
        "records": [
            {
                "id": 1,
                "actor": "agent-example",
                "operation": "action.sent",
                "command_key": "example-key-1",
                "request_hash": "c" * 64,
                "record_id": "action-1",
                "at": "2026-01-03T09:05:30Z",
            }
        ],
    }
    full["manifest"] = pc.build_manifest(
        full["sections"],
        created_at=full["manifest"]["created_at"],
        producer=full["manifest"]["producer"],
        source=full["manifest"]["source"],
        redactions=full["manifest"]["redactions"],
    )
    errors, _ = pc.validate_bundle(full)
    check("bundle with an events section validates", errors == [], str(errors))
    v2_with_events, _ = pc.import_to_v2(copy.deepcopy(full))
    check(
        "non-v2 sections preserved under portable_extensions on import",
        v2_with_events.get("portable_extensions", {}).get("events")
        == full["sections"]["events"]["records"],
    )
    rebundled = pc.convert_v2(copy.deepcopy(v2_with_events))
    check(
        "bundle -> v2 -> bundle restores the events section",
        rebundled["sections"]["events"] == full["sections"]["events"]
        and "events" not in rebundled["manifest"]["missing_sections"],
    )

    # Negative cases.
    tampered = copy.deepcopy(bundle)
    tampered["sections"]["commitments"]["records"][0]["description"] = "tampered"
    errors, _ = pc.validate_bundle(tampered)
    check("tampered section content fails the hash check",
          any("sha256" in e for e in errors), str(errors))

    tampered = copy.deepcopy(bundle)
    tampered["manifest"]["sections"]["actions"]["count"] = 99
    errors, _ = pc.validate_bundle(tampered)
    check("tampered manifest count fails",
          any("count" in e for e in errors), str(errors))

    broken = copy.deepcopy(bundle)
    broken["sections"]["commitments"]["records"][0]["source_id"] = "source-missing"
    broken["manifest"]["sections"]["commitments"]["sha256"] = pc.section_hash(
        broken["sections"]["commitments"]["records"]
    )
    errors, _ = pc.validate_bundle(broken)
    check("broken commitment -> source reference fails",
          any("source-missing" in e for e in errors), str(errors))

    broken = copy.deepcopy(bundle)
    broken["sections"]["receipts"]["records"][0]["action_id"] = "action-missing"
    broken["manifest"]["sections"]["receipts"]["sha256"] = pc.section_hash(
        broken["sections"]["receipts"]["records"]
    )
    errors, _ = pc.validate_bundle(broken)
    check("broken receipt -> action reference fails",
          any("action-missing" in e for e in errors), str(errors))

    absent = copy.deepcopy(bundle)
    del absent["sections"]["command_ledger"]
    errors, _ = pc.validate_bundle(absent)
    check("absent canonical section fails (missing must be explicit)",
          any("command_ledger" in e and "absent" in e for e in errors), str(errors))

    invented = copy.deepcopy(bundle)
    invented["manifest"]["sections"]["events"]["count"] = 0
    errors, _ = pc.validate_bundle(invented)
    check("invented zero for a missing section fails",
          any("invented zeros" in e for e in errors), str(errors))

    smuggled = copy.deepcopy(bundle)
    smuggled["sections"]["actions"]["records"][0]["lease_token"] = "fictional"
    smuggled["manifest"]["sections"]["actions"]["sha256"] = pc.section_hash(
        smuggled["sections"]["actions"]["records"]
    )
    errors, _ = pc.validate_bundle(smuggled)
    check("credential field inside a bundle fails validation",
          any("lease_token" in e for e in errors), str(errors))

    duplicate = copy.deepcopy(bundle)
    duplicate["sections"]["tasks"]["records"].append(
        copy.deepcopy(duplicate["sections"]["tasks"]["records"][0])
    )
    duplicate["manifest"]["sections"]["tasks"]["count"] = 2
    duplicate["manifest"]["sections"]["tasks"]["sha256"] = pc.section_hash(
        duplicate["sections"]["tasks"]["records"]
    )
    errors, _ = pc.validate_bundle(duplicate)
    check("duplicate record id in a section fails",
          any("duplicate id" in e for e in errors), str(errors))

    wrong_major = copy.deepcopy(bundle)
    wrong_major["format_version"] = "2.0"
    wrong_major["manifest"]["format_version"] = "2.0"
    errors, _ = pc.validate_bundle(wrong_major)
    check("unsupported major version fails",
          any("format_version" in e for e in errors), str(errors))

    # Shipped fictional example bundle, when present.
    example = os.path.join(HERE, "..", "examples", "portable", "example-bundle.json")
    if os.path.exists(example):
        with open(example, encoding="utf-8") as fh:
            example_bundle = json.load(fh)
        errors, warnings = pc.validate_bundle(example_bundle)
        check("shipped example bundle validates", errors == [], str(errors))
        check(
            "shipped example bundle is complete",
            example_bundle["manifest"]["completeness"] == "complete",
        )
        example_v2 = os.path.join(
            HERE, "..", "examples", "portable", "example-v2-export.json"
        )
        if os.path.exists(example_v2):
            with open(example_v2, encoding="utf-8") as fh:
                shipped_v2 = json.load(fh)
            converted = pc.convert_v2(copy.deepcopy(shipped_v2))
            errors, _ = pc.validate_bundle(converted)
            check("shipped v2 example converts to a valid partial bundle",
                  errors == [] and converted["manifest"]["completeness"] == "partial",
                  str(errors))
            back, _ = pc.import_to_v2(converted)
            check("shipped v2 example round-trips exactly",
                  back == strip_redacted(shipped_v2))
    else:
        print("skip shipped example bundle (not found next to this script)")

    print(f"\n{len(PASSED)} passed, {len(FAILED)} failed")
    return 1 if FAILED else 0


if __name__ == "__main__":
    sys.exit(main())
