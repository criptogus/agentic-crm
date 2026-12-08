#!/usr/bin/env python3
"""Portable contract tool for Agentic CRM (format v1).

Standalone, standard library only. Implements docs/PORTABLE-CONTRACT.md:

  validate  Check a portable bundle: structure, manifest counts and SHA-256
            hashes, stable IDs, cross-references between commitments,
            actions, approvals and receipts, and the no-secrets rule.
  convert   Convert a current `agentic-crm/v2` record export into a portable
            bundle v1. Sections the v2 export does not contain are marked
            explicitly "missing" (count/hash null, never invented zeros).
            Unknown fields are preserved; credential fields are redacted and
            the redactions are declared in the manifest.
  import    Convert a portable bundle v1 back to the `agentic-crm/v2` shape.
            Sections with no v2 counterpart are preserved under
            `portable_extensions` so nothing is silently dropped.

Exit codes: 0 = ok, 1 = validation/conversion failure, 2 = usage error.
"""

import argparse
import copy
import hashlib
import json
import sys
from datetime import datetime, timezone

FORMAT = "agentic-crm-portable"
FORMAT_VERSION = "1.0"
SUPPORTED_MAJOR = 1
TOOL_VERSION = "1.0.0"
V2_SCHEMA = "agentic-crm/v2"

# Canonical sections of portable format v1, in document order.
SECTIONS = [
    "opportunities",
    "commitments",
    "actions",
    "approvals",
    "receipts",
    "sources",
    "insights",
    "signals",
    "tasks",
    "triage",
    "memory_notes",
    "events",
    "read_audit",
    "command_ledger",
]

# v2 export key -> portable section, for sections carried verbatim.
V2_TO_SECTION = {
    "deals": "opportunities",
    "commitments": "commitments",
    "actions": "actions",
    "sources": "sources",
    "insights": "insights",
    "signals": "signals",
    "native_tasks": "tasks",
}
SECTION_TO_V2 = {v: k for k, v in V2_TO_SECTION.items()}

# Sections the v2 export cannot supply. approvals/receipts are derived from
# actions; the rest are honestly missing until the product emits them.
V2_MISSING = ["triage", "memory_notes", "events", "read_audit", "command_ledger"]

# Credential-bearing field names that must never appear in a bundle, at any
# depth. Values are redacted on convert; validate rejects bundles that carry
# them. Hashes of payloads/requests (payload_hash, request_hash) are not
# credentials and are allowed; digests of live tokens are not.
FORBIDDEN_FIELDS = {
    "lease_token",
    "token",
    "token_sha256",
    "access_token",
    "refresh_token",
    "api_key",
    "apikey",
    "password",
    "passwd",
    "secret",
    "client_secret",
    "private_key",
    "authorization",
    "cookie",
    "session",
    "credential",
    "credentials",
}


def canonical_bytes(value):
    """Canonical JSON encoding used for section hashes (see contract doc)."""
    return json.dumps(
        value, sort_keys=True, separators=(",", ":"), ensure_ascii=False
    ).encode("utf-8")


def section_hash(records):
    return hashlib.sha256(canonical_bytes(records)).hexdigest()


def find_secrets(value, path="$"):
    """Yield (path, field) for forbidden credential fields with a value."""
    if isinstance(value, dict):
        for key, item in value.items():
            if key.lower() in FORBIDDEN_FIELDS and item not in (None, "", [], {}):
                yield (f"{path}.{key}", key)
            yield from find_secrets(item, f"{path}.{key}")
    elif isinstance(value, list):
        for i, item in enumerate(value):
            yield from find_secrets(item, f"{path}[{i}]")


def redact_secrets(value, section, record_id, redactions, path=""):
    """Return a copy with forbidden fields removed; record each redaction."""
    if isinstance(value, dict):
        out = {}
        for key, item in value.items():
            field_path = f"{path}.{key}" if path else key
            if key.lower() in FORBIDDEN_FIELDS and item not in (None, "", [], {}):
                redactions.append(
                    {
                        "section": section,
                        "record_id": record_id,
                        "field": field_path,
                        "reason": "credential fields are never exported",
                    }
                )
                continue
            out[key] = redact_secrets(item, section, record_id, redactions, field_path)
        return out
    if isinstance(value, list):
        return [
            redact_secrets(item, section, record_id, redactions, f"{path}[{i}]")
            for i, item in enumerate(value)
        ]
    return value


def derive_approvals(actions):
    """Normalized approval records derived from actions' embedded approval."""
    out = []
    for action in actions:
        approval = action.get("approval")
        if isinstance(approval, dict) and approval:
            record = {"id": f"{action.get('id')}:approval", "action_id": action.get("id")}
            record.update(copy.deepcopy(approval))
            out.append(record)
    return out


def derive_receipts(actions):
    """Normalized receipt records derived from actions' attempts."""
    out = []
    for action in actions:
        for i, attempt in enumerate(action.get("attempts") or []):
            if isinstance(attempt, dict) and attempt.get("receipt_ref"):
                record = {
                    "id": f"{action.get('id')}:receipt:{i}",
                    "action_id": action.get("id"),
                    "attempt_index": i,
                    "receipt_ref": attempt["receipt_ref"],
                }
                for field in ("outcome", "detail", "recorded_at", "started_at", "actor"):
                    if attempt.get(field):
                        record[field] = attempt[field]
                out.append(record)
    return out


def build_manifest(sections, created_at, producer, source, redactions):
    manifest_sections = {}
    missing = []
    for name in SECTIONS:
        section = sections[name]
        if section["status"] == "present":
            records = section["records"]
            manifest_sections[name] = {
                "status": "present",
                "count": len(records),
                "sha256": section_hash(records),
            }
        else:
            manifest_sections[name] = {
                "status": section["status"],
                "count": None,
                "sha256": None,
            }
            if section["status"] == "missing":
                missing.append(name)
    # Preserve manifest entries for extension (x-*) sections too.
    for name, section in sections.items():
        if name in manifest_sections:
            continue
        if section.get("status") == "present":
            records = section.get("records") or []
            manifest_sections[name] = {
                "status": "present",
                "count": len(records),
                "sha256": section_hash(records),
            }
        else:
            manifest_sections[name] = {
                "status": section.get("status", "missing"),
                "count": None,
                "sha256": None,
            }
    return {
        "format": FORMAT,
        "format_version": FORMAT_VERSION,
        "created_at": created_at,
        "producer": producer,
        "source": source,
        "completeness": "partial" if missing else "complete",
        "missing_sections": missing,
        "sections": manifest_sections,
        "redactions": redactions,
    }


def convert_v2(v2, created_at=None):
    """Convert an agentic-crm/v2 export dict to a portable bundle dict."""
    if not isinstance(v2, dict) or v2.get("schema") != V2_SCHEMA:
        raise ValueError(f"input is not a {V2_SCHEMA} export (schema field mismatch)")
    redactions = []
    sections = {}

    # Sections restored from a previous portable round-trip, if present.
    extensions_in = v2.get("portable_extensions")
    restored = extensions_in if isinstance(extensions_in, dict) else {}

    for v2_key, name in V2_TO_SECTION.items():
        if v2_key not in v2:
            sections[name] = {
                "status": "missing",
                "reason": f"key {v2_key!r} absent from the {V2_SCHEMA} export",
            }
            continue
        records = v2[v2_key]
        if records is None:
            records = []
        if not isinstance(records, list):
            raise ValueError(f"{v2_key} must be a list")
        clean = [
            redact_secrets(
                copy.deepcopy(record),
                name,
                record.get("id") if isinstance(record, dict) else None,
                redactions,
            )
            for record in records
        ]
        sections[name] = {"status": "present", "records": clean}

    actions = (
        sections["actions"]["records"]
        if sections["actions"]["status"] == "present"
        else []
    )
    for name, derived in (
        ("approvals", derive_approvals(actions)),
        ("receipts", derive_receipts(actions)),
    ):
        if name in restored and isinstance(restored[name], list):
            sections[name] = {"status": "present", "records": copy.deepcopy(restored[name])}
        elif sections["actions"]["status"] == "present":
            sections[name] = {"status": "present", "records": derived}
        else:
            sections[name] = {
                "status": "missing",
                "reason": "actions absent from the source export; cannot derive",
            }

    for name in V2_MISSING:
        if name in restored and isinstance(restored[name], list):
            sections[name] = {"status": "present", "records": copy.deepcopy(restored[name])}
        else:
            sections[name] = {
                "status": "missing",
                "reason": (
                    f"the {V2_SCHEMA} export does not contain {name}; "
                    "the product must emit this section for full fidelity "
                    "(see docs/PORTABLE-CONTRACT.md)"
                ),
            }
    # Extension sections carried through portable_extensions.
    for name, records in restored.items():
        if name not in sections and isinstance(records, list):
            sections[name] = {"status": "present", "records": copy.deepcopy(records)}

    known_keys = set(V2_TO_SECTION) | {"schema", "exported_at", "note", "portable_extensions"}
    extra = {k: copy.deepcopy(v) for k, v in v2.items() if k not in known_keys}
    # Unknown top-level values are preserved, but never with credentials.
    extra = redact_secrets(extra, "extensions", None, redactions)

    created = created_at or v2.get("exported_at") or datetime.now(timezone.utc).isoformat()
    bundle = {
        "format": FORMAT,
        "format_version": FORMAT_VERSION,
        "manifest": build_manifest(
            sections,
            created_at=created,
            producer={"name": "scripts/portable_contract.py", "version": TOOL_VERSION},
            source={"format": V2_SCHEMA, "exported_at": v2.get("exported_at")},
            redactions=redactions,
        ),
        "sections": {name: sections[name] for name in SECTIONS if name in sections},
        "extensions": {
            "source_export": {
                "schema": V2_SCHEMA,
                "exported_at": v2.get("exported_at"),
                "note": v2.get("note"),
                "extra": extra,
            }
        },
    }
    for name, section in sections.items():
        if name not in bundle["sections"]:
            bundle["sections"][name] = section
    return bundle


def import_to_v2(bundle, exported_at=None):
    """Convert a portable bundle dict back to the agentic-crm/v2 shape."""
    errors, warnings = validate_bundle(bundle)
    if errors:
        raise ValueError("invalid bundle: " + "; ".join(errors))
    sections = bundle["sections"]
    source_export = (bundle.get("extensions") or {}).get("source_export") or {}

    v2 = {"schema": V2_SCHEMA}
    # Restore unknown top-level fields first so canonical keys win on clash.
    for key, value in (source_export.get("extra") or {}).items():
        v2[key] = copy.deepcopy(value)

    actions = []
    for name, v2_key in SECTION_TO_V2.items():
        section = sections.get(name) or {}
        if section.get("status") == "present":
            v2[v2_key] = copy.deepcopy(section["records"])
            if name == "actions":
                actions = v2[v2_key]

    # Synthesize embedded approval/attempts from the normalized sections when
    # an action does not already carry them (foreign producers may emit only
    # the normalized form).
    approvals = (sections.get("approvals") or {}).get("records") or []
    receipts = (sections.get("receipts") or {}).get("records") or []
    by_id = {a.get("id"): a for a in actions if isinstance(a, dict)}
    for approval in approvals:
        action = by_id.get(approval.get("action_id"))
        if action is not None and not action.get("approval"):
            embedded = {
                k: copy.deepcopy(v)
                for k, v in approval.items()
                if k not in ("id", "action_id")
            }
            action["approval"] = embedded
    for receipt in receipts:
        action = by_id.get(receipt.get("action_id"))
        if action is None:
            continue
        attempts = action.setdefault("attempts", [])
        if not any(
            isinstance(t, dict) and t.get("receipt_ref") == receipt.get("receipt_ref")
            for t in attempts
        ):
            attempt = {"receipt_ref": receipt.get("receipt_ref")}
            for field in ("outcome", "detail", "recorded_at", "started_at", "actor"):
                if receipt.get(field):
                    attempt[field] = receipt[field]
            attempts.append(attempt)

    # Preserve every present section that has no v2 counterpart (including
    # approvals/receipts when they carry more than the derived form), so a
    # later convert restores the bundle without loss.
    portable_extensions = {}
    for name, section in sections.items():
        if section.get("status") != "present":
            continue
        if name in SECTION_TO_V2:
            continue
        if name == "approvals" and section["records"] == derive_approvals(actions):
            continue
        if name == "receipts" and section["records"] == derive_receipts(actions):
            continue
        portable_extensions[name] = copy.deepcopy(section["records"])
    if portable_extensions:
        v2["portable_extensions"] = portable_extensions

    v2["exported_at"] = (
        exported_at
        or source_export.get("exported_at")
        or (bundle.get("manifest") or {}).get("created_at")
    )
    missing = (bundle.get("manifest") or {}).get("missing_sections") or []
    if source_export.get("note"):
        v2["note"] = source_export["note"]
    else:
        v2["note"] = (
            "Record export reconstructed from a portable bundle v1; "
            + (
                "missing sections in the bundle: " + ", ".join(missing) + ". "
                if missing
                else "bundle was complete. "
            )
            + "Sections without a v2 counterpart are under portable_extensions."
        )
    return v2, warnings


def _ids(records):
    return {str(r["id"]) for r in records if isinstance(r, dict) and r.get("id") not in (None, "")}


def validate_bundle(bundle, allow_unverifiable=False):
    """Return (errors, warnings) for a portable bundle dict."""
    errors, warnings = [], []
    if not isinstance(bundle, dict):
        return ["bundle must be a JSON object"], warnings
    if bundle.get("format") != FORMAT:
        errors.append(f"format must be {FORMAT!r}, got {bundle.get('format')!r}")
    version = str(bundle.get("format_version") or "")
    try:
        major = int(version.split(".")[0])
    except ValueError:
        major = None
    if major != SUPPORTED_MAJOR:
        errors.append(f"unsupported format_version {version!r} (this tool reads major {SUPPORTED_MAJOR})")

    manifest = bundle.get("manifest")
    if not isinstance(manifest, dict):
        errors.append("manifest is required and must be an object")
        manifest = {}
    if manifest.get("format") not in (None, FORMAT):
        errors.append("manifest.format disagrees with bundle format")
    if manifest.get("format_version") not in (None, bundle.get("format_version")):
        errors.append("manifest.format_version disagrees with bundle format_version")
    manifest_sections = manifest.get("sections")
    if not isinstance(manifest_sections, dict):
        errors.append("manifest.sections is required and must be an object")
        manifest_sections = {}

    sections = bundle.get("sections")
    if not isinstance(sections, dict):
        errors.append("sections is required and must be an object")
        sections = {}

    for name in SECTIONS:
        if name not in sections:
            errors.append(
                f"section {name!r} is absent; every canonical section must be "
                "present with an explicit status (present/missing/not_applicable)"
            )
    for name, section in sections.items():
        if name not in SECTIONS and not name.startswith("x-"):
            warnings.append(f"unknown section {name!r} (extension sections should use the x- prefix)")
        if not isinstance(section, dict) or section.get("status") not in (
            "present",
            "missing",
            "not_applicable",
        ):
            errors.append(f"section {name!r} must declare status present/missing/not_applicable")
            continue
        entry = manifest_sections.get(name)
        if not isinstance(entry, dict):
            errors.append(f"manifest has no entry for section {name!r}")
            continue
        if entry.get("status") != section["status"]:
            errors.append(f"manifest status for {name!r} disagrees with the section")
        if section["status"] == "present":
            records = section.get("records")
            if not isinstance(records, list):
                errors.append(f"section {name!r} is present but records is not a list")
                continue
            if entry.get("count") != len(records):
                errors.append(
                    f"manifest count for {name!r} is {entry.get('count')!r}, actual {len(records)}"
                )
            if entry.get("sha256") != section_hash(records):
                errors.append(f"manifest sha256 for {name!r} does not match the section content")
            seen = set()
            for record in records:
                if not isinstance(record, dict):
                    errors.append(f"section {name!r} contains a non-object record")
                    continue
                rid = record.get("id")
                if rid in (None, ""):
                    errors.append(f"section {name!r} contains a record without a stable id")
                elif str(rid) in seen:
                    errors.append(f"section {name!r} contains duplicate id {rid!r}")
                else:
                    seen.add(str(rid))
        else:
            if section.get("records"):
                errors.append(f"section {name!r} is {section['status']} but carries records")
            if not section.get("reason"):
                errors.append(f"section {name!r} is {section['status']} without a reason")
            if entry.get("count") is not None or entry.get("sha256") is not None:
                errors.append(
                    f"manifest for {section['status']} section {name!r} must use null "
                    "count/sha256, never invented zeros"
                )

    declared_missing = manifest.get("missing_sections")
    actual_missing = sorted(
        name for name in SECTIONS if (sections.get(name) or {}).get("status") == "missing"
    )
    if isinstance(declared_missing, list) and sorted(declared_missing) != actual_missing:
        errors.append("manifest.missing_sections disagrees with the sections")
    expected_completeness = "partial" if actual_missing else "complete"
    if manifest.get("completeness") not in (None, expected_completeness):
        errors.append(
            f"manifest.completeness must be {expected_completeness!r} for this bundle"
        )

    # No-secrets rule, anywhere in the bundle.
    for path, field in find_secrets(bundle):
        errors.append(f"forbidden credential field {field!r} at {path}; bundles never carry secrets")

    # Cross-references. Entity IDs (brain notes, contacts) are namespaced
    # references that may live outside the bundle and are not resolved here.
    def records_of(name):
        section = sections.get(name) or {}
        return section["records"] if section.get("status") == "present" else None

    def check_ref(owner, field, target_section, target_id):
        if target_id in (None, ""):
            return
        records = records_of(target_section)
        if records is None:
            message = (
                f"{owner} references {field}={target_id!r} but section "
                f"{target_section!r} is not present, so the reference is unverifiable"
            )
            (warnings if allow_unverifiable else errors).append(message)
        elif str(target_id) not in _ids(records):
            errors.append(
                f"{owner} references missing {target_section} record {target_id!r} via {field}"
            )

    for c in records_of("commitments") or []:
        owner = f"commitment {c.get('id')!r}"
        check_ref(owner, "opportunity_id", "opportunities", c.get("opportunity_id"))
        check_ref(owner, "source_id", "sources", c.get("source_id"))
        check_ref(owner, "fulfilled_by_action", "actions", c.get("fulfilled_by_action"))
        for ev in c.get("evidence") or []:
            if isinstance(ev, dict) and ev.get("kind") == "source":
                check_ref(owner, "evidence.id", "sources", ev.get("id"))
    for a in records_of("actions") or []:
        owner = f"action {a.get('id')!r}"
        payload = a.get("payload") or {}
        if isinstance(payload, dict):
            check_ref(owner, "payload.opportunity_id", "opportunities", payload.get("opportunity_id"))
            check_ref(owner, "payload.commitment_id", "commitments", payload.get("commitment_id"))
    for name in ("sources", "insights", "signals", "tasks"):
        for record in records_of(name) or []:
            check_ref(
                f"{name[:-1]} {record.get('id')!r}",
                "opportunity_id",
                "opportunities",
                record.get("opportunity_id"),
            )
    actions_by_id = {str(a.get("id")): a for a in records_of("actions") or []}
    for approval in records_of("approvals") or []:
        owner = f"approval {approval.get('id')!r}"
        check_ref(owner, "action_id", "actions", approval.get("action_id"))
        action = actions_by_id.get(str(approval.get("action_id")))
        embedded = (action or {}).get("approval")
        if isinstance(embedded, dict) and embedded:
            for field, value in embedded.items():
                if approval.get(field) != value:
                    errors.append(
                        f"{owner} disagrees with the approval embedded in action "
                        f"{approval.get('action_id')!r} on field {field!r}"
                    )
    for receipt in records_of("receipts") or []:
        owner = f"receipt {receipt.get('id')!r}"
        check_ref(owner, "action_id", "actions", receipt.get("action_id"))
        action = actions_by_id.get(str(receipt.get("action_id")))
        attempts = (action or {}).get("attempts") or []
        if attempts and not any(
            isinstance(t, dict) and t.get("receipt_ref") == receipt.get("receipt_ref")
            for t in attempts
        ):
            errors.append(
                f"{owner} receipt_ref {receipt.get('receipt_ref')!r} does not appear "
                f"in the attempts of action {receipt.get('action_id')!r}"
            )
    return errors, warnings


def load_json(path):
    with open(path, encoding="utf-8") as fh:
        return json.load(fh)


def write_json(path, value):
    with open(path, "w", encoding="utf-8") as fh:
        json.dump(value, fh, indent=2, ensure_ascii=False, sort_keys=False)
        fh.write("\n")


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    sub = parser.add_subparsers(dest="command", required=True)

    p_validate = sub.add_parser("validate", help="validate a portable bundle")
    p_validate.add_argument("bundle")
    p_validate.add_argument(
        "--allow-unverifiable",
        action="store_true",
        help="downgrade references into missing sections to warnings",
    )

    p_convert = sub.add_parser("convert", help=f"convert a {V2_SCHEMA} export to a bundle")
    p_convert.add_argument("input")
    p_convert.add_argument("output")
    p_convert.add_argument("--created-at", help="manifest created_at (RFC3339); defaults to the export time")

    p_import = sub.add_parser("import", help=f"convert a bundle back to the {V2_SCHEMA} shape")
    p_import.add_argument("input")
    p_import.add_argument("output")
    p_import.add_argument("--exported-at", help="exported_at for the reconstructed export")

    args = parser.parse_args(argv)
    try:
        if args.command == "validate":
            bundle = load_json(args.bundle)
            errors, warnings = validate_bundle(
                bundle, allow_unverifiable=args.allow_unverifiable
            )
            for warning in warnings:
                print(f"warning: {warning}", file=sys.stderr)
            if errors:
                for error in errors:
                    print(f"error: {error}", file=sys.stderr)
                print(f"INVALID: {len(errors)} error(s)", file=sys.stderr)
                return 1
            manifest = bundle.get("manifest") or {}
            counts = {
                name: entry.get("count")
                for name, entry in (manifest.get("sections") or {}).items()
            }
            print(
                f"OK: portable bundle v{bundle.get('format_version')} "
                f"completeness={manifest.get('completeness')} counts={counts}"
            )
            return 0
        if args.command == "convert":
            bundle = convert_v2(load_json(args.input), created_at=args.created_at)
            errors, _ = validate_bundle(bundle)
            if errors:
                for error in errors:
                    print(f"error: {error}", file=sys.stderr)
                return 1
            write_json(args.output, bundle)
            manifest = bundle["manifest"]
            print(
                f"converted: completeness={manifest['completeness']} "
                f"missing={manifest['missing_sections']} "
                f"redactions={len(manifest['redactions'])} -> {args.output}"
            )
            return 0
        if args.command == "import":
            v2, warnings = import_to_v2(load_json(args.input), exported_at=args.exported_at)
            for warning in warnings:
                print(f"warning: {warning}", file=sys.stderr)
            write_json(args.output, v2)
            print(f"imported: {V2_SCHEMA} shape -> {args.output}")
            return 0
    except (OSError, ValueError, json.JSONDecodeError) as exc:
        print(f"error: {exc}", file=sys.stderr)
        return 1
    return 2


if __name__ == "__main__":
    sys.exit(main())
