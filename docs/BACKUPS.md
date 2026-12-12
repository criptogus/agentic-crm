# Encrypted backups

Alpha 0.9 creates consistent, encrypted backups and lets the host agent store them
in the customer's own Dropbox, OneDrive or Google Drive. The CRM still has no
connectors: it writes sealed files to a local folder; the customer's sync app or the
host agent moves them.

## What a backup contains

One `agentic-crm-<UTC time>.tar.gz.age` file plus a `.json` manifest:

- `crm.db` — a consistent snapshot taken with `VACUUM INTO`, safe while agents write;
- `config.json` and `policy.json` (token digests only, never tokens);
- native brain notes (Markdown), when the workspace uses the native brain.

External brains are not copied; they belong to their own system and backup.
The archive is encrypted with [age](https://age-encryption.org) to the owner's
public key(s). This machine can create backups but cannot read them: the private key
lives with the owner, off the machine. The manifest has no customer data: file name,
time, schema version, size and SHA-256 of the sealed file.

## Owner setup (once)

```sh
crm backup-keygen --out ~/agentic-crm-backup.key     # prints the public key (age1...)
```

Move the private key file to a password manager or offline storage, and keep two
copies. **Without it, no backup can be restored.** Then add to `config.json`:

```json
"backup": {
  "dir": "/Users/you/Dropbox/Apps/agentic-crm",
  "recipients": ["age1..."],
  "interval_hours": 24,
  "keep_daily": 7, "keep_weekly": 4, "keep_monthly": 12
}
```

`recipients` may list up to 10 keys (e.g. owner and a second administrator).
With `interval_hours` set, the background worker creates a backup whenever the last
one is older than that. Rotation keeps the newest backup of each of the last N days,
weeks and months and deletes the rest from the local folder.

## Getting backups off the machine

| Option | How | When |
|---|---|---|
| A. Sync folder (default) | Point `backup.dir` inside the folder the Dropbox, OneDrive or Google Drive desktop app syncs | The customer already runs the desktop app; works even if no agent is running |
| B. Agent upload | The GrokBot agent uploads each pending `.age` file and manifest with its own connector and reports the receipt | No desktop app, servers, or the customer prefers one controlled upload path |

Bootstrap sets option A up in one step:

```sh
python3 scripts/bootstrap.py --workspace ~/crm --backup-dir "~/Dropbox/Apps/agentic-crm" \
  --backup-recipient age1...      # from `crm backup-keygen` on another device
```

Without `--backup-recipient`, bootstrap generates the key pair and leaves the private
key in `MOVE-THIS-backup-private.key` inside the workspace; move it off the machine
right away. The backup folder must be separate from the workspace.

Typical sync folders (confirm on the customer's machine):

- Dropbox: `~/Dropbox/` (macOS may use `~/Library/CloudStorage/Dropbox/`)
- OneDrive: `~/OneDrive/` on Windows, `~/Library/CloudStorage/OneDrive-<name>/` on macOS
- Google Drive for desktop: `~/Library/CloudStorage/GoogleDrive-<email>/My Drive/` on
  macOS, `G:\My Drive\` on Windows

Never put the live `crm.db` or the workspace itself in a sync folder: sync apps can
copy a database mid-write. Only `backup.dir` goes there.

Option B is described step by step in
[skills/backup-operator/SKILL.md](../skills/backup-operator/SKILL.md). The agent
records each upload with `crm_backups` (`op: "record_upload"`); the CRM accepts it only if the remote
size (and SHA-256, when given) matches the sealed file. `crm_backups` (`op: "status"`) lists
backups, uploads and pending uploads.

## Verify and restore (owner, with the private key)

```sh
crm verify-backup --from backup.tar.gz.age --identity ~/agentic-crm-backup.key
crm restore --from backup.tar.gz.age --identity ~/agentic-crm-backup.key --workspace ~/crm-restored
```

Verification decrypts into a temporary folder, checks the manifest checksum and the
database integrity, and deletes the copy. Restore requires a new or empty target and
never overwrites a workspace. Run a verification at least monthly.

## Limits

Backups are point-in-time; changes after the last backup are lost on restore. Remote
retention and deletion are up to the storage provider; the CRM only rotates the local
folder. Old backups keep data that was later erased in the live CRM until they
rotate out; set retention consistent with the customer's privacy obligations.

## Validation and recovery guarantees

Every archive has a unique timestamp/random filename and is published without
replacing an existing archive. The sidecar is required: verification rejects
missing or malformed metadata, size/hash mismatches, missing CRM files, unsupported
schema versions, unsafe archive entries and incomplete encrypted streams. Restore
validates in a private staging directory before publishing the workspace. Native
brain roots are rewritten to the restored `brain/` directory, including custom roots.

This release verifies schema v8 backups and limits archives to 4 GiB per file,
8 GiB total tar stream and 100,000 files. Creation rejects backups exceeding these
restore limits. External brains remain excluded and need their own backup strategy.

Retention and due scheduling consider only regular backup files whose manifest,
checksum and workspace ledger agree. Unrecognized, malformed or corrupted files
are left untouched and do not defer a new scheduled backup. The backup directory
must be outside the workspace. Scheduled creation requires `backups:run`; denial
and approval-required policies cannot be bypassed by the worker. A failed worker
cycle never triggers a scheduled backup.

Use `python3 scripts/verify.py` to exercise the complete suite, including actual
CLI/MCP/HTTP backup journeys, restore failures, unique concurrent archives, forged
manifests, scoped worker behavior and bootstrap's generated GrokBot connection.
These are synthetic local tests; they do not prove a cloud provider uploaded a file.

## Offline recovery drill for a separate key holder

When the CRM host only has a public recipient, keep the private identity on
the recovery machine. Use an approved private transfer for the sealed archive
and adjacent .json sidecar. Compare the archive digest against the independent
production ledger for this specific snapshot. A sidecar alone cannot establish
authenticity or freshness. Use a trusted binary on an owner-controlled machine
with an encrypted local temporary volume and sufficient space for extraction.

```sh
crm verify-backup --offline --from "$ARCHIVE" --identity - < "$OWNER_IDENTITY_FILE"
```

The command also accepts a trusted local secret manager's raw age identity
through a pipe. Do not pass key material in arguments, chat, logs or environment
variables. Do not use a remote model to retrieve the identity. Input is bounded
to 64 KiB. Only use this owner CLI command locally. No agent tool receives keys.

This drill checks the manifest, ciphertext hash, decryption, complete archive
stream, safe extraction, database integrity, foreign keys, schema agreement,
required core tables and basic configuration shape. It accepts schemas 20, 21
and 22 for inspection. Ordinary restore and backup retention still use the
current schema only. Private temporary files are removed on normal return.
After a crash inspect the private temporary volume for recovery directories.

A successful report contains the sealed digest, schema, integrity and
`archive_verified=true`. It intentionally returns `runtime_verified=false` and
`external_sources_checked=false`. Compare the digest with the intended backup
and discard the result if a newer cutover snapshot is required. This does not
validate private source availability, permissions, complete config semantics,
worker startup, or a live rollback. Keep the matching old binary and run an
isolated restore with the real source configuration before production changes.
Never downgrade by swapping only the executable.

For a synthetic cross-version drill, run the following from a checkout that
includes offline verification. The previous executable creates an encrypted
external-brain fixture. The new one checks it after the source has been moved
offline. The script separately exercises upgrade and rollback with replay.

```sh
python3 scripts/verify_upgrade.py --old "$CRM_026" --new "$CRM_CANDIDATE" --before 20 --after 22 --encrypted
```
