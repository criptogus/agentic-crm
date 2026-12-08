# People, teams and visibility

Alpha 0.8 lets agents that work for different people and teams share one workspace
without seeing everything. A workspace is still the boundary between companies;
inside it, the owner decides who sees what in `policy.json`.

## Who is who

Each agent principal can carry three optional fields:

```json
{"id": "ana_sdr", "role": "sdr", "person": "Ana", "team": "south", "visibility": "team", "token_sha256": "..."}
```

- `person`: the human the agent works for. Several agents can belong to one person.
- `team`: the person's team.
- `visibility`: `own`, `team` or `all`. Defaults by role: lead_gen, sdr and sales see
  their **team**; crm_manager, approver and worker see **all**. Without a team, `team`
  becomes `own`; without a person or team, `all`. Policies written before 0.8 (no
  visibility) keep seeing everything.

Bootstrap: `--agents ana_sdr:sdr:Ana:south,bia:sales:Bia:south,caio:sales:Caio:north,ops:crm_manager:Gus`
(format `id:role[:person[:team[:visibility]]]`). `crm_status` (`section: "whoami"`) shows your person,
team and visibility; `crm_status` (`section: "directory"`) lists agents, people and teams (never tokens).

## What visibility covers

An opportunity is visible when it is unassigned, owned by you, or owned by an agent
inside your visibility (same person for `own`, same team for `team`). Everything
attached to an opportunity follows it: briefs, next actions, signals, insights,
drafts, commitments, actions, fulfillment, analytics, scoreboards and timelines.
A hidden opportunity cannot be referenced by ID in any command; the answer is
`not_found`, so its existence is not confirmed.

Retrying a command you already completed still works after a handoff moved the
opportunity out of your sight (the original result is replayed).

## Private and shared sources

`record_source` takes `visibility`: `private` (only agents of the same person),
`team` (default) or `shared` (everyone in the workspace). The verbatim text follows
that rule; commitments extracted from it follow their opportunity. Use `private`
for a one-to-one call whose transcript should stay with its owner while the promises
are tracked by the team.

## Handoffs between people

Changing an opportunity's owner is the handoff. Every change of owner is recorded
with who made it and appears in `crm_get_context` timeline as `handoff`
(`ana_sdr → caio_sales`). After a handoff to another team, the previous agent loses
sight of the opportunity unless its visibility covers the new owner.

## Reports per person and team

`crm_reports` (`kind: "scoreboard"`, `group_by: agent | person | team`) returns, for what you may see:
opportunities by category (open, won, lost), open and won value per currency, and
the follow-through report (on-time rate, overdue promises, outcomes) per group.

## Limits

Event metadata from `crm_events` (actor, operation, record ID) and brain
entities from `crm_search` are not filtered by visibility. Jobs are scheduler
internals and not filtered. Visibility is an organizational boundary enforced by the
CRM for authenticated agents; it is not encryption, and anyone with the workspace
files or the OS account sees everything. Use separate workspaces for separate
companies.

## Enforcement and validation

Scoreboards require `commitments:read`, `actions:read`, `opportunities:read` and
`analytics:read`. Pipeline history is limited to currently visible opportunities.
Visibility lookup errors fail closed rather than returning unfiltered records.
Command visibility (including signal acknowledgment, insight reservations and
source evidence) is checked inside the mutation transaction after replay lookup.
A handoff replay returns its original result; replayed dispatch never authorizes a
send and does not expose newer action state after visibility is lost.

Run `python3 scripts/verify.py` for the full suite, including real CLI, MCP, HTTP
and bootstrap people/team journeys. Tests use isolated synthetic workspaces; no
private brain or live recipient is used as a mutation fixture.
