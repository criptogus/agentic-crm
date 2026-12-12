# Read-only entity projection v1

Use this contract when an approved external system owns people and organizations.
It needs no Markdown export. The CRM cannot write through this adapter. Keep the
projection in an owner-controlled private directory outside the repository.
The projector is trusted. CRM checks shape and freshness, not signatures or
cross-restart rollback of an independently replaced file.

## SQLite reference publisher

Provide an approved local table or view named `brain_entities_v1` with the following
columns. The owner prepares this source independently. Never modify the source
database during a sync.

| Field | Contract |
| --- | --- |
| namespace | Stable ASCII key, unique per authority |
| revision | Integer, contiguous from 1 per namespace, append only |
| id | Immutable ASCII key within namespace, including after restoration |
| kind | person or organization, immutable |
| name | Display name up to 512 UTF-8 bytes, empty allowed on deletion |
| deleted | Integer 0 or 1 |
| status, confidentiality | Required text, matching the configured CRM access policy |

Keys start with an alphanumeric character, followed by up to 127 alphanumerics,
dots, underscores or hyphens. Use an index unique on (namespace, revision).
Never project secrets. Only project fields authorized for the host. CRM filters
blocked and hidden rows at read time. The private file contains those rows too.

```sh
python3 scripts/brain_bridge.py --database /private/source.db --directory /private/projection --namespace people
```

The directory must already exist. The publisher reads SQLite in read-only mode,
checks the previous state against the source, applies a contiguous delta and
atomically replaces entities.json. A rename uses the same ID and a higher
revision. A tombstone removes visibility. A later live row restores that ID.
The publisher rechecks historical state on each batch, so its work includes a
history scan. It supports up to 10,000 events per batch including the checkpoint,
10,000 retained IDs including tombstones and 16 MiB per file. Do not prune the
feed in place. Stop on gaps or conflicts. Inspect the publisher and checkpoint
before clearing a leftover .entities.lock after a crash.

An unchanged feed exits nonzero unless explicitly revalidated with `--refresh`.
Only refresh a current authority. The timestamp measures the last successful
local read, not freshness of an upstream replica. Review changes and active
counts separately. The latter counts nondeleted rows before CRM visibility rules.

## Configure a new workspace

Use the following as brain.json. This example explicitly selects CRM-owned tasks
only for a host without another ledger. For canonical external tasks, keep the
existing JSON task provider and namespace. Do not create a second ledger.

```json
{"mode":"json","root":"/private/projection","namespace":"people","tasks":{"mode":"native"}}
```

```sh
crm setup --workspace /private/new-crm --profile agent-full --brain-config brain.json --no-worker
```

Other trusted publishers can produce the same file. Replace the example timestamp
with current UTC. Emit exactly one latest record per ID, unique positive revisions,
and a cursor equal to the highest revision. Reject empty feeds. Snapshots older
than five minutes or dated in the future fail closed.

```json
{"version":1,"namespace":"people","generated_at":"2026-12-12T12:00:00Z","cursor":1,"entities":[{"id":"one","kind":"person","name":"Example","revision":1,"deleted":false,"status":"active","confidentiality":"public"}]}
```

Run `python3 scripts/e2e_brain_bridge.py /path/to/crm` against a matching binary
for the synthetic four-layout journey. Verify a known ID and task authority
under the runtime's real scopes separately. This adapter covers identities,
not arbitrary content, external writes, task synchronization or permission grants.
