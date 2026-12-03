---
id: <company>-<segment>            # e.g. acme-midmarket-saas
version: 0.1.0
status: draft                      # draft | active | retired
owner_approved_at:                 # ISO date, filled only after explicit owner approval
language: <language used with customers>
applies_to_roles: [lead_gen, sdr, sales, crm_manager]
---
# Playbook: <name>

> Method: skills/playbook-author/SKILL.md. Replace every `<...>`. Delete guidance
> lines in italics once filled. Unknowns go to "Open questions", never guessed.

## 1. Offer

- **What we sell:** <product/service in one sentence>
- **Problem it solves:** <customer's words, with source>
- **Price range / currency:** <range, currency> · **Typical cycle:** <days/weeks>
- **Proof we can cite:** <cases, numbers, testimonials — each with a source link or ID>
- **What we do NOT sell / do not promise:** <out-of-scope list>

## 2. Ideal customer

| Field | Fit | Not a fit |
|---|---|---|
| Segment / industry | | |
| Size (people, revenue) | | |
| Region / language | | |
| Trigger events (why now) | | |
| Disqualifiers | | |

### Buying roles

| Role | Typical title | Cares about | Common objection |
|---|---|---|---|
| Decision maker | | | |
| Champion | | | |
| Influencer / user | | | |
| Blocker (legal, procurement, IT) | | | |

## 3. Stages

*The owner defines these as a pipeline in `config.json` (`schema.pipelines`; see
docs/SCHEMA-AND-REALTIME.md). Propose the pipeline and custom fields here; agents
cannot change the schema themselves. Use an `account` pipeline for post-sale.*

*Read `crm://schema`; replace the example stages below with configured stages.
Criteria must be observable in recorded sources or fields.*

| CRM stage | Our name | Entry criteria | Exit criteria | Owner role | Max days before stale |
|---|---|---|---|---|---|
| lead | | | | lead_gen | |
| qualified | | | | sdr → sales | |
| proposal | | | | sales | |
| won | | Signed / paid evidence recorded | — | sales | — |
| lost | | Reason recorded with quote | — | any | — |

**Qualification framework:** <e.g. need, authority, budget, timing — define each as a
yes/no question with the evidence that answers it>

## 4. Plays

*One row per repeatable move. Every play needs a stop condition.*

| ID | Trigger | Role | Action | Channel | Timing | Stop condition | Metric |
|---|---|---|---|---|---|---|---|
| P1 first-touch | New lead matching ICP | sdr | Personalized intro citing one trigger event | email | within 1 business day | reply, opt-out, or 3 touches | reply rate |
| P2 meeting follow-up | Meeting source recorded | owner | crm_sources (record) → crm_commitments (save) → recap message | email | same day | recap delivered | on-time rate |
| P3 our commitment due | Commitment (us) due in ≤2 days | owner | Plan the promised deliverable | per commitment | before due | commitment fulfilled | on-time rate |
| P4 their commitment due | Commitment (them) overdue | owner | Polite reminder with the quoted promise | <channel> | due + 2 days | done, or 2 reminders | — |
| P5 stale | No change past stage max days | crm_manager | Review, reassign or close as lost with reason | — | weekly | updated or closed | stale count |
| <P6…> | | | | | | | |

**Cadence ceiling:** max <n> outbound touches per person per <period>, across all agents.

## 5. Handoffs

| From → To | When | What must already be recorded | How |
|---|---|---|---|
| lead_gen → sdr | Lead created and matches ICP | Entity, source used, trigger event | owner = sdr agent |
| sdr → sales | Qualification exit criteria met | Qualification evidence, commitments, next meeting | owner = sales agent |
| any → crm_manager | Stuck, conflict or escalation | Reason, links to sources | owner = manager, signal acknowledged |

## 6. Objections

| Objection (customer's words) | What is usually behind it | Response principle | Proof to cite |
|---|---|---|---|
| | | | |

## 7. Metrics and targets

| Metric | Source in CRM | Target (hypothesis until measured) |
|---|---|---|
| On-time commitment rate | crm_reports (kind: fulfillment).on_time_rate | |
| Overdue commitments (ours) | crm_reports (kind: fulfillment).by_owner.us.overdue | 0 |
| Stage conversion | crm_reports (kind: analytics) / opportunities | |
| Unknown outcomes left > 24h | crm_reports (kind: fulfillment).attention | 0 |

## 8. Open questions

- <question> — suggested default: <default> — asked to owner on <date>

## 9. Changelog

| Version | Date | Change | Evidence | Expected effect |
|---|---|---|---|---|
| 0.1.0 | | First draft | | |

## Validation checklist

- [ ] Every claim about customers, proof or results has a source.
- [ ] Every stage has observable entry and exit criteria.
- [ ] Every play has a trigger, role, timing and stop condition.
- [ ] Cadence ceiling defined and compatible with all plays combined.
- [ ] Handoffs say what must be recorded before the owner changes.
- [ ] Dry run on 3 opportunities passed GUARDRAILS.md and VOICE.md.
- [ ] Owner approved; `status: active`, `owner_approved_at` and `version` set.
