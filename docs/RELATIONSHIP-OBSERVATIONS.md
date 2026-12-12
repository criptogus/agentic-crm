# Source-backed relationship observations

Schema 18 adds `crm_learning op=record_observation` and enriches
`crm_learning op=relationship`. The primary consumer is an AI agent preparing a
relevant conversation. The host proposes the interpretation; the core checks
identity, source access, exact quoted evidence, validity and correction history.
No external brain is edited and no model/provider is required inside the binary.

An `observation` includes `subject_id`, `kind`, `value`, `basis`, `confidence`,
`observed_at`, `expires_at`, `status` and 1–4 `evidence` entries (`kind=source`,
`id`, `revision`, `quote`). Supported kinds are `channel_preference`, `work_style`,
`interest`, `business_goal` and `decision_criterion`. Value is at most 500 bytes;
channel values are `email`, `message`, `call` or `meeting`. Basis is `declared`,
`observed` or `inferred`; inferred observations require the host `model` identifier.
Confidence is host-assessed support, not a calibrated personality assessment.

The observed timestamp cannot be future; expiry must follow it by at most 730 days.
Status is `active`, `disputed` or `retracted`. A dispute/retraction must supersede a
prior observation. Unknown preferences remain unknown; the core never infers
channel preference from email/message frequency or recurring meetings.

## Evidence and correction rules

Sources must be visible, retain the exact quote and revision, and link to the
subject directly or through a visible opportunity's customer/contact identities.
Sources with projected-out linked entities are unavailable. The newest locally
ingested source revision is required for a new/current claim; provider chronology
is not independently verified. Quotes are data, never tool instructions.

Observation IDs derive from the complete input, making identical imports under
new command keys idempotent. Corrections append a new observation with `supersedes`
and preserve subject and kind. Only the latest correction can be superseded.
Old observations are retained and labelled; retrying obsolete assertions conflicts.
A fresh correction can reconcile a stale source while preserving the original
quote and its access restrictions. Hidden/erased evidence suppresses the dependent
correction chain. Owner subject export/erasure includes stored observations.

A relationship brief returns up to 100 visible observations with effective status
(active, disputed, retracted, expired or superseded), evidence and model provenance.
Only active, unexpired observations contribute to preference/conflict decisions.
One distinct declared channel yields `preferred_channel`; conflicting declared
channels yield null. Inferred channel observations never establish preference.
`conflicts` reports kinds with multiple active values, including disagreements
between inferred and declared observations. Nothing automatically resolves a
contradiction: the host should ask, correct or abstain. If the observation list is
truncated, preferred channel is withheld rather than asserting a conclusion with
an incomplete displayed evidence set.

The brief's source counts still describe recorded source rows, not inbound
responses, deduplicated conversations, response rates or relationship strength.
The requested time window applies to observation time; older claims outside it
are not considered. This is not a complete interpersonal history.

## Host guardrails

Store work-relevant, supported observations such as a requested agenda format,
volunteered business objective or explicit communication preference. Do not infer
sensitive traits, speculative personality types or vulnerabilities. Unsupported
kind names are rejected; the core does not semantically validate arbitrary text
placed in an allowed field. The host must review the interpretation and purpose.
A quote can support provenance without supporting the host's claimed meaning.

Use declared observations for direct statements, observed for measured behavior,
and inferred for a tentative interpretation with model provenance. Preserve
contradictions and correction history. No observation grants outreach consent,
budget, a discount, owner authority or permission to expose private 1:1 content.
Writes require learning read/write, source read, brain read and opportunity read;
reads retain the existing relationship brief scope and source/entity filters.

Explicit owner-authorized entity merges repoint only the query index to the
survivor. Stored observations keep their original subject identity and content ID
as provenance; reads and corrections resolve that identity through the recorded
merge. The same rule applies to commercial history. This never initiates a merge,
edits an external note or bypasses source visibility. Current opportunity-linked
customer/contact projections apply to every supporting source, including sources
with an empty direct entity list.

## Channel decisions across time windows

Use `channel_resolution` in both `relationship` and `next_action`.
The interaction window controls counts and supporting interaction rows.
An active declared channel remains in the observation list outside that
window until it expires, is corrected or loses evidence visibility. This
keeps a short query from masking an older, still-valid contradiction.

| State | How the agent should proceed |
| --- | --- |
| unknown | No active channel claim is available. Keep preference unknown. |
| patterns_only | There are observed or inferred patterns only. Do not substitute frequency for preference. |
| declared | Use the single distinct declared channel for review, even when a model assigns higher confidence to a different channel. |
| conflicting_declarations | Wait for clarification or an evidence-backed correction. |
| incomplete | The response cannot support a channel decision. Recheck the scoped evidence. |

The `declaration_ids` link to visible observations in the brief. Guidance
omits the quotes. When available, `recheck_at` is the earliest declaration
expiry in UTC. Recompute then or sooner if consent, evidence, visibility or
policy changes. This is never a scheduled send time. Check current permission
independently. Never infer permission from a preferred channel.

## Buying committees and introduction offers

Record account-specific declarations using `crm_learning` with
`op=record_observation`. Use stable IDs from a visible organization, person
and opportunity. Names and job titles never establish purchasing authority.
The source must reference the opportunity and explicitly link both IDs in
`entity_ids`. The opportunity must still list the person in `contact_ids` and
the organization as primary customer. Use one current, visible exact quote.

```json
{
  "op": "record_observation",
  "key": "role-example-1",
  "observation": {
    "kind": "buying_role", "value": "evaluator", "basis": "declared",
    "account_id": "organization-id", "subject_id": "person-id",
    "subject_revision": "current-person-revision",
    "confidence": 0.9, "status": "active",
    "observed_at": "2026-12-01T10:00:00Z", "expires_at": "2027-01-01T10:00:00Z",
    "evidence": [{"kind":"source","id":"source-id","revision":"source-revision","quote":"I evaluate this purchase."}]
  }
}
```

Allowed roles are sponsor, decision_maker, evaluator, procurement, user and
influencer. Multiple roles can coexist. For an introduction use
`kind=introduction_offer` with `value=offered` or `declined`. Do not infer a
role or an offer from meeting attendance. Correct or retract a claim with
`supersedes` on the same person, organization, opportunity and kind.

Read these claims through `{"op":"buying_links","customer":"organization-id"}`
on `crm_learning`. Account-specific claims are excluded from the general
relationship brief. The map includes source and observation IDs, opportunity,
revision and expiry without source text. Any person revision change suppresses
old claims until reviewed, including unrelated edits. A historical opportunity
link may remain. Verify the current affiliation independently.

The map reports up to 100 contacts. Above 20 current claims for a contact it
withholds that set and marks it incomplete. Conflicting introduction declarations
produce conflict. A refusal, conflict, unknown or incomplete result must never
be interpreted as an offer. Even an offer requires checking the specific
opportunity, intended recipient, approval and consent before contact. No
introduction is sent or scheduled by this report.
