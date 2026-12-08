# Duplicates, merges and company branches

## Find duplicates

`crm_contacts` `op=duplicates` lists groups of people or organizations that look
like the same record. Nothing is merged by this call.

| Confidence | Why |
|---|---|
| `likely` | Same email, same phone (digits only, last 10) or, for organizations, same website domain |
| `possible` | Same name only, ignoring case, accents and legal suffixes (Ltda, S/A, Inc...); for people, also the same company or no company |

Already merged records are left out. Requires `brain:read` and `contacts:read`.

## Merge one duplicate

```json
{"op": "merge", "key": "merge:ana", "merge": {
  "survivor_id": "native:...", "duplicate_id": "native:...", "reason": "same_email"}}
```

- Needs `opportunities:manage` (the `crm_manager` role); SDR and sales agents are refused.
- Both records must be visible to the caller and of the same kind (two people or two
  organizations). A record that was already merged cannot be merged again.
- The CRM moves its own references from the duplicate to the survivor in one
  transaction: opportunity `entity_id` and `contact_ids`, source `entity_ids`, NPS
  answers, marketing touches and journey enrollments. Earlier merges into the
  duplicate now point at the survivor. The result reports how many records moved.
- Brain notes are not changed (external brains stay read-only). Archive or edit the
  duplicate note at its source if you want it gone there too.
- After a merge, `crm_get_entity` and `crm_get_context` with the duplicate's ID
  answer for the survivor (`merged_from` shows the old ID), and `crm_search` no
  longer lists the duplicate.
- `op=merges` lists the merge history with who merged, when and why. A data-subject
  erasure removes merge records for that subject.

Merges are explicit and audited; there is no automatic merge. A contact that
does not confidently match any profile — including a `possible` group that is
only a similar name — waits in the identity triage queue with an owner, an
SLA deadline and the open question recorded (`crm_contacts` `op=triage_add`);
resolving triage records the decision and still merges nothing by itself.
See [FOLLOWUP-TRIAGE-PANEL](FOLLOWUP-TRIAGE-PANEL.md).

## Headquarters and branches

An organization can name its parent organization in metadata `parent_id`:

```json
{"key": "acme-recife", "entity": {"kind": "organization", "name": "Acme Recife",
  "metadata": {"parent_id": "native:ACME_HQ_ID"}}}
```

- The parent must be an existing organization; an organization cannot be its own
  parent or a parent of its parent (no cycles). People cannot have `parent_id`.
- In an external brain, the same `parent_id` frontmatter field is read.
- `crm_get_context` with an organization's `entity_id` adds `account`: `parent`,
  `ancestors` (up the chain), `subsidiaries` (every branch below, branches of branches
  included) and `family_open_total`: open opportunities and amount per currency across
  the whole family, counting only opportunities the caller can see.
- A headquarters whose deals all sit at its branches still returns its context,
  as long as the caller can see at least one of those deals.
