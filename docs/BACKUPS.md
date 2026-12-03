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
records each upload with `record_backup_upload`; the CRM accepts it only if the remote
size (and SHA-256, when given) matches the sealed file. `crm_backup_status` lists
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
