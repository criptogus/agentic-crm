# Repeatable external-brain integration

Two optional Python 3 standard-library helpers reuse the CRM's existing contracts.
They work for any product/service and agent runtime. They do not register a daemon,
contact a model, send a message, repair external notes or grant new agent scopes.
Use a private working directory; source snapshots, reports and backups may contain
personal information and must not be committed to the product repository.

## Import, back up and reconcile

First use `crm import-suggest`, review the plan and install its reviewed schema in
`config.json` as described in [adoption](ADOPTION.md). The helper requires an
explicit stable `source.namespace`, an absolute source path, and a stable
`source.id_column` for CSV. Markdown identity uses the relative note path within
the namespace; renaming a note requires an explicit identity migration.

```sh
python3 scripts/verify_integration.py \
  --binary /path/to/crm --workspace /private/crm \
  --plan /private/reviewed-plan.json --output-dir /private/check-001
```

The default performs a dry run and compares source records with existing CRM
records. It exits nonzero when the source is empty/invalid, doctor finds no entities
or parse issues, or records differ. This is not a silent successful no-op. To apply
an approved mapping, use a **new output directory** and explicit `--apply`:

```sh
python3 scripts/verify_integration.py \
  --binary /path/to/crm --workspace /private/crm \
  --plan /private/reviewed-plan.json --output-dir /private/import-001 --apply
```

The batch pins source bytes, verifies a nonempty error-free dry run, saves a
consistent SQLite backup plus config/policy, applies using the existing importer,
replays the import, and requires all records to match in `shadow-report`. It also
checks original source hashes. Success means the selected mapped values match;
it does **not** prove complete migration of unmapped notes, contacts, history,
financial truth or production agent behavior. It never deletes source or CRM
records and never merges people on similar names.

The owner must review amount scales, currencies, stages and owner mappings.
Unknown amounts are not verified zeros. Do not map a missing amount into revenue
analytics or infer currency, ownership or terminal outcomes to make a check pass.
Original notes remain authoritative. A successful import cannot validate these
business judgments for you.

Stop other writers to the workspace during acceptance. The pinned source prevents
mid-import source changes from changing the batch, but the importer is not a
cross-system transaction. A failed apply can be partial (`applied: null` when the
command outcome is unknown). Inspect the private logs and reconcile before retry
or restore. Backups are private **unencrypted** local files; use the normal
[encrypted backup workflow](BACKUPS.md) for off-host retention. Do not restore
blindly over work another agent committed after the backup. This helper imports
into a pre-initialized workspace and never initializes an absent database.

## Read-only canonical SQLite task bridge

Map an existing task table's columns and states using the fictional
[example mapping](../examples/integration/task-mapping.json). The example SQL is
only for a disposable fixture; never seed it into a real ledger.

```sh
python3 scripts/task_bridge.py \
  --database /private/canonical.db \
  --mapping /private/task-mapping.json \
  --output /private/canonical-tasks.json --interval 15
```

Run once by omitting `--interval`. A host may supervise the foreground loop; no
scheduler is installed. Configure the existing brain's task provider separately:

```json
{"tasks":{"mode":"json","path":"/private/canonical-tasks.json",
          "namespace":"my-canonical-system","max_age_seconds":60}}
```

The bridge reads SQLite in `mode=ro`, preserves opaque IDs, and hashes the mapped
row (including its source revision) for the CRM revision. It publishes a private
snapshot atomically. Identical source rows retain revisions across restarts;
changed contents invalidate old scheduled-action references. It never writes or
reopens a canonical task, and CRM writes to this provider remain rejected.
Only the canonical system's own writer can validate transitions and evidence.

Every source state needs an explicit mapping. `done` requires a configured,
nonempty completion-evidence column; presence is not proof that the evidence is
true. `withhold` omits blocked/unreviewed records from schedulable tasks, including
from task lookups; it does not mark them complete. Choose this mapping deliberately.
This minimal adapter projects general tasks, not evidence-bearing `follow_up`
fields, due dates or source history. Extend the source adapter explicitly if those
semantics are needed; do not silently discard them from an existing integration.

Missing/empty sources, duplicate IDs, unsupported states, invalid fields, outputs
that overlap source files and snapshots over 1 MiB fail. The last valid output is
preserved on error and not refreshed. It can remain usable until the configured
freshness limit expires; the CRM then fails closed, never falling back to native
tasks. The bridge exits nonzero on failure; host monitoring must surface it.
A zero eligible-task result also fails this integration gate: an intentionally
empty ledger needs separate operator acceptance, not a fabricated task.

**Select the actual authority.** Polling an old copied database repeatedly makes
its snapshot recent, not its business data current. This helper cannot discover
whether a SQLite file is the current production ledger. A synthetic fixture proves
local compatibility only. Verify the canonical host/path and its writer before
production use. Do not point it at a synchronized copy with unknown lag.

## Malformed external YAML

Run `crm doctor` and inspect the affected source notes privately. The CRM deliberately
does not rewrite external YAML: duplicate keys may encode conflicting facts.
Use the source system's supported writer and expected revision/hash, preserve a
byte-for-byte backup, retain every conflicting value without inferring identity,
and compare the body and unrelated metadata before/after. Run the source's quality
gate and doctor again. No bulk normalize, overwrite or merge is implied by this guide.

## Reproduce acceptance

`python3 scripts/verify.py` includes `scripts/e2e_integration.py` with disposable
fictional sources. It exercises import/replay/backup, malformed-source refusal,
canonical completion and failure cases, actual CLI/HTTP and stdio MCP. For a
published binary use `scripts/verify.py --binary /path/to/crm`.

Use [the reusable skill](../skills/verify-integration/SKILL.md) for an operator-led
run. Report source coverage, exclusions and live versus synthetic scope separately.
