# Portable contract v1 — export and import without lock-in

Roadmap R6 asks for portable contracts so an owner can leave, migrate, or
re-implement against this CRM without reverse-engineering its database. This
document defines that contract: an open, versioned JSON bundle that carries
the operational record of a workspace — commitments, actions and approvals,
receipts, sources and citations, memory notes, tasks, triage, events, read
audit and the command ledger — with a manifest that says exactly what is
inside and, just as importantly, what is not.

This is a specification plus a standalone reference tool
(`scripts/portable_contract.py`, Python standard library only). It does not
change the Go product in this increment; the product-side implementation
requirements are listed at the end, with acceptance criteria.

## Three different things: backup, record export, portable bundle

Do not confuse them; each answers a different question.

| Artifact | Question it answers | Format | Restore? |
|---|---|---|---|
| Encrypted backup ([BACKUPS](BACKUPS.md)) | "The machine died; give me my workspace back." | Sealed snapshot of `crm.db`, config/policy (token digests only) and native brain notes | Yes — `crm restore`, same product, owner's private key |
| Record export (`crm export`, schema `agentic-crm/v2`) | "Show me the current records." | JSON: deals, commitments, actions, sources, insights, signals, native tasks | **No.** The export itself and [COMMANDS-AND-POLICY](COMMANDS-AND-POLICY.md) say so: it omits the command ledger, audit, reasoning reservations, budgets, lease tokens, external tasks and brain files |
| Portable bundle (this contract, format `agentic-crm-portable` v1) | "Give me everything, in an open format another implementation can import." | JSON bundle: manifest + sections (below) | By contract: any conforming importer, including a future native one |

The bundle does not replace the backup. A backup is a sealed, product-shaped
snapshot for disaster recovery; a bundle is plaintext, implementation-neutral
data for portability. A bundle is therefore as sensitive as the CRM itself —
store and move it with the same care, encrypt it at rest, and never commit
one to Git.

## The honest gap today

The current `agentic-crm/v2` export cannot produce a complete bundle, and
this contract does not pretend otherwise. Converting a v2 export today yields
a **partial** bundle:

- Present, carried verbatim: `opportunities` (v2 `deals`), `commitments`,
  `actions`, `sources`, `insights`, `signals`, `tasks` (v2 `native_tasks`).
- Derived from actions: `approvals` (the approval embedded in each action)
  and `receipts` (attempt `receipt_ref` values). These are normalized views;
  the embedded form in `actions` stays canonical in v1.
- **Missing, explicitly:** `triage`, `memory_notes`, `events`, `read_audit`,
  `command_ledger`. The v2 export does not contain triage items, brain/memory
  notes, the event ledger, the read audit or the command ledger, so a
  converted bundle declares each of them `missing` with a reason and a null
  count/hash. It never writes a zero it did not verify.

Full fidelity requires the product to emit the missing sections natively.
That is a requirement on the product, listed under
[Product implementation requirements](#product-implementation-requirements-next-work)
— not a property of today's export. `examples/portable/example-bundle.json`
shows a complete bundle (all sections present) with fictional data so
importers can be built and tested before the product emits every section;
its manifest says where the extra sections came from. It is a fixture, not
evidence that the current binary produces one.

## Bundle shape

```json
{
  "format": "agentic-crm-portable",
  "format_version": "1.0",
  "manifest": { "...": "see Manifest" },
  "sections": {
    "opportunities":  { "status": "present", "records": [ ] },
    "triage":         { "status": "missing", "reason": "..." },
    "memory_notes":   { "status": "present", "records": [ ] }
  },
  "extensions": { }
}
```

Machine-readable schema: `examples/portable/portable-bundle.schema.json`
(JSON Schema draft 2020-12). The schema checks structure; the reference
validator additionally checks hashes, counts, cross-references and the
no-secrets rule, which JSON Schema cannot express.

### Sections

Every canonical section must appear in `sections` with an explicit `status`:

- `present` — `records` is the complete list for the exported scope. An
  empty list is a verified empty section and legitimately counts 0.
- `missing` — the producer could not supply this section. Requires a
  `reason`; carries no records; manifest count/hash are `null`.
- `not_applicable` — the producer's model has no such concept (for example a
  deployment with no read audit). Requires a `reason`; count/hash `null`.

Absence of a section key is a validation error, not a synonym for missing.
Extension sections use the `x-` prefix (for example `x-quotes`) and follow
the same status rules; unknown non-`x-` sections are a warning.

| Section | Contents | Record identity | Source in v2 export |
|---|---|---|---|
| `opportunities` | Deals/opportunities with stage, amounts, entity links, version | `id` | `deals`, verbatim |
| `commitments` | Promises with owner, due date, state, evidence citations, fulfillment link | `id` | `commitments`, verbatim |
| `actions` | Outbound actions: payload, payload hash, state, embedded approval, attempts | `id` | `actions`, verbatim minus credentials |
| `approvals` | Normalized approvals: `action_id`, actor, decision, authority, time | `id` (`<action_id>:approval` when derived) | Derived from `actions[].approval` |
| `receipts` | Normalized delivery receipts: `action_id`, `receipt_ref`, outcome, time | `id` (`<action_id>:receipt:<n>` when derived) | Derived from `actions[].attempts[]` |
| `sources` | Source records (meetings, messages, notes) with revision and text, the citation targets | `id` | `sources`, verbatim |
| `insights` | Recorded assessments tied to an opportunity version | `id` | `insights`, verbatim |
| `signals` | Automation signals tied to an opportunity version | `id` | `signals`, verbatim |
| `tasks` | Native tasks, including follow-ups with completion evidence / archive reason | `id` | `native_tasks`, verbatim |
| `triage` | Identity-triage items: question, owner, SLA deadline, state, outcome | `id` | **Missing** — product must emit |
| `memory_notes` | Memory/brain notes: kind, title, revision, confidentiality, frontmatter, body (native notes); external notes as namespaced references with revision (see Privacy) | `id` (namespaced, e.g. `native:...`) | **Missing** — product must emit |
| `events` | Event ledger: actor, operation, command key, request hash, record ID, time | `id` (integer sequence is acceptable) | **Missing** — product must emit |
| `read_audit` | Read/refusal audit: actor, tool, record ID, decision, time; never content or queries | `id` | **Missing** — product must emit |
| `command_ledger` | Idempotency ledger: actor, key, request hash, original result | `id` (`<actor>:<key>` suggested) | **Missing** — product must emit |

Other product state that has no canonical section yet — opportunity stage /
owner / close-date history, quotes and commercial events, consents and
opt-outs, experiments, budgets and reasoning reservations — must not be
silently dropped by a producer that claims completeness. Until a minor
version of this contract names sections for them, a native producer either
carries them as `x-` extension sections or declares the bundle partial and
names the omission in the manifest. Budgets and live reasoning reservations
are operational state, not history; a producer may declare them
`not_applicable` as an extension with that reason.

### Manifest

```json
{
  "format": "agentic-crm-portable",
  "format_version": "1.0",
  "created_at": "2026-01-04T00:00:00Z",
  "producer": { "name": "scripts/portable_contract.py", "version": "1.0.0" },
  "source": { "format": "agentic-crm/v2", "exported_at": "2026-01-04T00:00:00Z" },
  "completeness": "partial",
  "missing_sections": ["triage", "memory_notes", "events", "read_audit", "command_ledger"],
  "sections": {
    "opportunities": { "status": "present", "count": 1, "sha256": "<hex>" },
    "triage":        { "status": "missing", "count": null, "sha256": null }
  },
  "redactions": [
    { "section": "actions", "record_id": "action-1", "field": "lease_token",
      "reason": "credential fields are never exported" }
  ]
}
```

Rules:

- `completeness` is `partial` if and only if `missing_sections` is
  non-empty. A partial bundle must never be described, in UI or prose, as a
  complete export or a restore point.
- Every section in `sections` has a manifest entry with the same `status`.
- For a `present` section, `count` is the exact record count and `sha256` is
  the SHA-256 of the canonical JSON encoding of the `records` array:
  UTF-8, object keys sorted, no insignificant whitespace
  (`separators=(",", ":")`), non-ASCII characters unescaped. Anyone can
  recompute it; the validator does.
- For `missing`/`not_applicable`, `count` and `sha256` are `null`. Writing
  `0` or the hash of `[]` for data you do not have is inventing a number and
  fails validation.
- `redactions` declares every credential field removed before export, by
  section, record and field path — never with its value.

### Stable IDs and references

- Record IDs are stable across exports of the same workspace, unique within
  their section, and never reassigned to a different record. A producer that
  cannot keep an ID stable must say so in the manifest; importers treat IDs
  as opaque.
- Entity IDs (people, companies, memory notes) are namespaced references
  (for example `native:example-contact`). They may point outside the bundle
  — an external brain keeps its own notes — so validators do not require
  them to resolve inside the bundle.
- References that must resolve when the target section is present:
  `commitments[].opportunity_id` → opportunities,
  `commitments[].source_id` and source-kind `evidence[].id` → sources,
  `commitments[].fulfilled_by_action` → actions,
  `actions[].payload.opportunity_id` → opportunities,
  `actions[].payload.commitment_id` → commitments,
  `approvals[].action_id` and `receipts[].action_id` → actions, and
  `opportunity_id` on sources, insights, signals and tasks → opportunities.
  A reference into a `missing` section is unverifiable: validation fails by
  default and can be downgraded to a warning (`--allow-unverifiable`) for
  inspecting partial bundles. A reference to a non-existent record in a
  present section always fails.
- When both forms exist, normalized `approvals`/`receipts` must agree with
  the approval/attempts embedded in `actions`. A foreign producer may emit
  only the normalized form; the reference importer then synthesizes the
  embedded form for the v2 shape.

### Unknown fields are preserved

Records are carried with every field of their source representation,
including fields this contract version does not know. Converters must not
drop unknown record fields, unknown top-level fields, or unknown sections:
the reference tool preserves unknown v2 top-level fields under
`extensions.source_export.extra`, restores them on import, and carries
sections with no v2 counterpart through a `portable_extensions` key in the
v2 shape so bundle → v2 → bundle loses nothing. The only fields ever removed
are credential fields, and each removal is declared in
`manifest.redactions`.

### Privacy: what never goes in a bundle

- **Credentials, ever:** tokens, lease tokens, token digests, API keys,
  passwords, private keys, cookies, session material, authorization headers.
  The validator rejects a bundle containing a non-empty credential field
  (`lease_token`, `token`, `token_sha256`, `access_token`, `api_key`,
  `password`, `secret`, `private_key`, `authorization`, …) at any depth.
  Note that today's v2 export can include an action's `lease_token`; the
  converter redacts it and declares the redaction. Payload/request hashes
  are not credentials and are kept.
- **Config and policy secrets:** `config.json`/`policy.json` contents,
  principal token digests, backup recipients and paths are deployment
  configuration, not portable records. They belong to the encrypted backup,
  not the bundle.
- **Blocked memory:** notes whose confidentiality level blocks agent access
  (see [PRIVACY-AND-ISOLATION](PRIVACY-AND-ISOLATION.md)) must not be
  smuggled out through an export. A native producer exports memory notes
  under the same visibility rules as any other read, and records in the
  manifest how many notes were withheld and why — a count of withheld
  notes, never their content or titles.
- **External brains:** notes owned by an external system are exported as
  namespaced references with revision, not copied bodies, unless the owner
  explicitly chooses a full copy. The external system remains their source
  of truth and their backup.
- **Erasure:** a bundle is a copy. Data erased from the live CRM (subject
  erasure) remains in previously exported bundles until the owner deletes
  them, exactly as with backups. Retention of bundles is the owner's
  privacy obligation.
- The command ledger holds original command results and must be protected
  like CRM data; a producer must redact credential fields inside ledger
  results the same way as anywhere else.

## Versioning and compatibility

- `format_version` is `major.minor`. This document defines 1.0.
- Readers accept any `1.x`, preserve fields and sections they do not know,
  and reject other majors with a clear error instead of guessing.
- Minor versions may add optional fields and new canonical sections; a
  section added in a minor version is `missing` (with reason) in bundles
  from older producers, which keeps old bundles honest rather than invalid.
- Removing or renaming a section, changing hash canonicalization, or
  changing ID/reference semantics requires a new major version.
- The `agentic-crm/v2` record export keeps its own versioning; this contract
  does not rename it or claim it is a restore format.

## Reference tool

```sh
# Validate a bundle: structure, manifest counts/hashes, IDs,
# cross-references, no-secrets rule.
python3 scripts/portable_contract.py validate bundle.json

# Convert today's record export into a (partial) portable bundle.
python3 scripts/portable_contract.py convert export-v2.json bundle.json

# Convert a bundle back to the agentic-crm/v2 shape. Sections without a
# v2 counterpart are preserved under portable_extensions.
python3 scripts/portable_contract.py import bundle.json export-v2.json

# Tests: round-trip proof and negative cases, fictional fixtures only.
python3 scripts/test_portable_contract.py
```

Examples (fictional, `example.test`):

- `examples/portable/example-v2-export.json` — a v2 export as the product
  emits it today.
- `examples/portable/example-bundle.json` — a complete bundle, including
  the sections the product does not emit yet, for importer development.
- `examples/portable/portable-bundle.schema.json` — the JSON Schema.

The round-trip property the tests prove: v2 → bundle → v2 is semantically
equal to the original export, modulo the credential redactions declared in
the manifest; and bundle → v2 → bundle restores sections that have no v2
counterpart. Negative cases cover a tampered section hash, a tampered
manifest count, broken commitment/receipt references, an absent canonical
section, an invented zero for a missing section, a smuggled credential
field, duplicate record IDs and an unsupported major version.

## Product implementation requirements (next work)

This increment intentionally does not patch the Go product: an untested
exporter change is a risk, and the contract plus reference tool are useful
before the binary speaks it. For the product to emit complete bundles and
import them natively, in order:

1. **Emit the missing sections.** A native portable export (for example
   `crm export --portable`, CLI/MCP/HTTP) that includes `triage`,
   `memory_notes` (native bodies + frontmatter; external references with
   revision; blocked notes withheld with a declared count), `events`,
   `read_audit` and `command_ledger`, each with stable IDs, plus the
   opportunity-history and commercial/consent state either as canonical
   sections from a contract minor version or as declared `x-` extensions.
   Credential fields (including action lease tokens and anything inside
   ledger results) are redacted and declared.
2. **Manifest and completeness in the product.** The native export writes
   the manifest exactly as specified here, reports `partial` whenever any
   section is missing or withheld, and never reports invented zeros.
3. **Native import into an empty workspace**, with: validation before any
   write; a dry-run that reports counts, missing sections, redactions and
   reference errors; explicit owner approval bound to the bundle hash;
   idempotent re-import (same bundle, same result, no duplicates);
   conflict refusal instead of silent merge when IDs already exist with
   different content; and a post-import verification report. Importing a
   partial bundle must name the missing sections in its result and must not
   claim a full restore.
4. **Visibility parity.** Export and import obey the same scopes and
   confidentiality projection as other reads; a scoped agent cannot export
   records it cannot read, and export itself is audited.
5. **Conformance evidence.** The example bundle and the reference validator
   pass against a bundle produced by the real binary from a synthetic
   workspace, in the end-to-end suite — not only unit tests — including a
   second implementation or adapter consuming the bundle (roadmap R6's
   acceptance shape), with no implicit task duplication.

Acceptance for "portable" as a product claim: a complete bundle from a
synthetic workspace validates with `scripts/portable_contract.py`, imports
into a fresh workspace, re-exports to a semantically equal bundle (same
section hashes), and the partial-bundle path is exercised with the missing
sections named. Until then, the honest claim is: the contract and reference
tool exist; conversion from today's export is partial by construction.
