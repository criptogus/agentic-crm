# Adopting the CRM next to what you already have

Alpha 0.12 lets a company try the CRM without migrating anything: connect or import
what exists, run in shadow, measure divergence, then decide. Every command here is an
owner command run as the OS owner; agents cannot run them.

> **Nothing is migrated by itself.** The CRM reads a second brain in place, only from the
> mapped folders, and hides confidential notes from agents without
> `brain:read_confidential`. Deals require explicit import; previous pipeline history is not reconstructed automatically.
> Run the owner CLI `crm doctor` and read its `coverage` object.
> Agent `crm_status section=coverage` reports expose only caller-visible counts.

## 1. Import with a suggested schema

```sh
crm import-suggest --markdown ~/vault/Pipeline/Deals > plan.json   # or --csv deals.csv --id-column id
```

The CRM reads every record and proposes: which columns are title, stage, amount,
currency, owner, due date and next action; a pipeline built from the distinct stage
values with open/won/lost guessed from their names; typed custom fields (date,
number, boolean, enum or text) for the remaining columns. Contact and sensitive
columns (phone, email, documents, passwords) are never proposed as fields: keep them
in the brain. Review `plan.json`, copy `suggested_schema` into `config.json` →
`schema`, adjust `stage_map`, `owner_map` (source owner → agent ID) and
`amount_scale`, then:

```sh
crm import --workspace ~/crm --plan plan.json            # dry run: create/update/unchanged/errors
crm import --workspace ~/crm --plan plan.json --apply    # idempotent upsert by external_ref
```

Each opportunity keeps `external_ref` (`md:<source-hash>:<path>` or `csv:<source-hash>:<id>`). Re-running only
touches changed records and only the fields the plan maps.

## 2. Shadow mode

```sh
crm shadow-report --workspace ~/crm --plan plan.json
```

Compares the source (the truth during a pilot) with the CRM: `missing_in_crm`,
`missing_in_source` and `differs` with each field's source and CRM values, plus a
divergence rate. Run it daily during the pilot; re-import to converge.

## 3. Coexistence with legacy tools

[`examples/coexistence/lookup_shim.py`](../examples/coexistence/lookup_shim.py) keeps an
existing lookup command working: `CRM_BACKEND=legacy` (default) changes nothing;
`CRM_BACKEND=agentic` asks the CRM first and fails closed on denials and empty results. Availability fallback is off by default;
enable `SHIM_ALLOW_UNAVAILABLE_FALLBACK=1` only after the owner confirms equivalent
identity, projection and confidentiality controls in the legacy tool. Every fallback
is logged. `--stats` prints the fallback rate to
decide on promotion (for example below 2% over two weeks).

## 4. Stable identity

Mappings can derive a stable ID without changing source notes:

```json
{"folder":"People","kind":"person","name_field":"title","id_field":"id",
 "identity_fields":["external_id","linkedin","email"]}
```

The configured `id_field` takes precedence. Otherwise the first non-empty string in
`identity_fields` is trimmed, lowercased and hashed with SHA-256; the ID contains
the namespace, field name and first 24 hexadecimal characters, never the raw value.
Changing the selected field or its value changes the ID. Choose stable, unique values;
duplicates are reported and all affected notes are isolated. Hashes of predictable
values can still be guessed. Doctor reports counts by `id_field`, `identity_fields`
and `path` for scanned notes, including duplicates.

If none of these fields is populated, the ID uses the path and changes on rename.
`crm assign-ids --workspace ~/crm` lists notes without explicit IDs; `--apply` writes
a random ID into each note's frontmatter. External brains also need `--allow-external`.
`type` values with or without quotes are accepted.

## 5. Approval from another system

When another system already authorizes sends (a one-time token, a signature tool),
configure it in `config.json`:

```json
"execution": {"external_authorities": ["donna"], "require_external_authority": true}
```

Approvals then must cite `authority` and `authority_ref` (`crm_actions op=approve`);
both are stored on the action. The reference is an identifier, never a secret.

## 6. Smaller surface

- `modules` in `config.json` turns optional tool groups on or off; disabled tools are
  not even listed to agents. `intelligence`, `outbound`, `tasks`, `backups` and
  `reports` are on by default; `learning`, `revenue` and `marketing` are off until you
  set them to `true`, because they need data a new workspace does not have yet.
- `crm_search` takes `fields` to return only the metadata needed, saving tokens.
- `crm doctor` works with a policy too and reports notes without IDs, duplicate IDs,
  modules and opportunity owners missing from the policy.

## 7. Install without Go

Tagged releases publish binaries for Linux, macOS (Intel, Apple silicon) and Windows
with a `SHA256SUMS` file. `scripts/install.sh` picks the right one, verifies the
checksum (a mismatch installs nothing) and runs `crm setup` with your flags:

```sh
curl -fsSL https://raw.githubusercontent.com/criptogus/agentic-crm/main/scripts/install.sh \
  | sh -s -- --workspace ~/crm --mode approval
```

Pin a version with `CRM_VERSION=v0.18.0`; set `CRM_INSTALL_ONLY=1` to download only.
On Windows, download the `.zip` from Releases and run `crm setup`.

Import identity defaults to the canonical source path. Set `source.namespace` to a
stable owner-chosen name before moving an import source. Existing unnamespaced
references are not silently adopted: review and migrate them explicitly. Duplicate
source IDs and invalid existing note IDs fail closed. Empty imports fail; an empty
source in shadow-report still identifies records missing from that source.

## Agent operations activation

Use the [operating contract](AGENT-OPERATIONS.md) for authorized incremental intake,
role-specific decisions/actions, checkpoints, bounded host schedules and deployment
acceptance. The optional `scripts/agent_ops.py` coordinates leases and dependencies
without model calls. Its template is disabled by default; CRM setup and its worker
do not activate source imports or host crons. Live activation remains pending until
a real trigger and pilot journey are verified.

## Migration coverage verification

After installation or import, request `crm_status` with `section=coverage`.
Agent reports require brain/opportunity read scopes and count only caller-visible
records; they do not reveal hidden folders, global totals or other agents grants.
The owner runs `crm doctor --workspace DIR` for mapped-folder diagnostics and
compares them with an explicit source inventory. Unmapped sources and prior CRM
history cannot be inferred from record counts. Never claim a complete migration
without that reconciliation and acceptance of intentional exclusions. Session
discovery provides a static reminder and does not scan the brain for coverage.
Do not change external notes, broaden scopes or import data without source authority.

## Adopting for any relationship-based business

The CRM fits any business that runs on relationships — services, consulting,
B2B sales, agencies, clinics. Adoption is the same sequence everywhere; only
the instance configuration changes.

1. **Prerequisites.** One host for the binary and workspace, an agent runtime
   with MCP (or the CLI/HTTP surface), and the instance's channels decided:
   where conversations, meetings and email enter, and who may send.
2. **Install and choose the approval mode.** Run setup, keep the owner
   approval key with the owner, create one identity per agent role, and
   start in approval mode. Autonomous mode is an explicit later decision by
   the owner, channel by channel.
3. **Connect what exists.** Map the existing brain folders read-only or start
   with the native brain; import the pipeline with a suggested schema and run
   in shadow until the divergence rate is understood (sections 1–2 above).
   Nothing is migrated by itself.
4. **Configure the instance, privately.** Timezone and digest/alert times,
   intake channels, agent roles, the owner of identity decisions, the triage
   deadline and priority-tier vocabulary live in the operator's private
   configuration — not in this repository and not in the generic core. See
   the core/configuration split in [AGENT-OPERATIONS](AGENT-OPERATIONS.md).
5. **First digest and heartbeat.** Generate the first owner report from
   authorized CRM records and open follow-ups. Verify worker execution and
   report contents separately, then configure
   the authorized host routine and test its missed-run alert route. A heartbeat
   alone does not prove digest delivery. Report missing monitoring as not
   configured; same-day alerts require the host integration.
6. **Operate.** Review the triage queue weekly with its named owner, watch
   the [pilot metric](OPERATIONAL-PILOT.md) (policy-compliant commitments
   fulfilled on time over all confirmed actionable commitments due in the same
   period, keeping unknown outcomes in the denominator), and use the owner report as the
   single entry point. Select optional modules (`learning`, `revenue`,
   `marketing`) or the explicit
   `agent-full` profile as the owner requests. Enabled modules still need their
   source data; report missing prerequisites rather than inventing results.

Worked example, fictional: a small services agency maps its existing
people/company notes, imports its open deals in shadow mode for two weeks,
runs approval mode with a morning digest and a seven-day triage deadline,
and only then enables the revenue module. A solo consultant runs the same
core with one agent role, email-only intake and no optional modules. The
six unbreakable rules in [AGENT-OPERATIONS](AGENT-OPERATIONS.md) hold in
both cases.

## Repeatable integration acceptance

Use the [integration verification guide](INTEGRATION-VERIFICATION.md) for a private,
source-pinned import batch with backup, replay and shadow reconciliation, plus an
optional read-only SQLite canonical task bridge. All mappings remain operator-reviewed.
