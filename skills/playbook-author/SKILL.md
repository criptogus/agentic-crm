---
name: playbook-author
description: Create or revise a company's sales playbook, guardrails and voice for agents operating Agentic CRM. Use when an agent is set up for a new company, segment or role, or when results show the current playbook is not working.
---
# Authoring playbooks, guardrails and voice

Agentic CRM enforces **mechanics** (evidence, versions, approvals, single dispatch,
receipts, budgets, ownership). It does not know **how a company sells**. That knowledge
lives in three documents per playbook, written by agents with the owner, kept in the
company's own brain and read by every agent before it acts:

| Document | Answers | Template |
|---|---|---|
| `PLAYBOOK.md` | Who we sell to, what we offer, stages, plays, handoffs, metrics | `playbooks/_template/PLAYBOOK.md` |
| `GUARDRAILS.md` | What agents must never do, what needs approval, when to stop | `playbooks/_template/GUARDRAILS.md` |
| `VOICE.md` | How we sound, words we use and avoid, examples per channel | `playbooks/_template/VOICE.md` |

One company can have several playbooks (per segment, product or market). Each agent
role (lead_gen, sdr, sales, crm_manager) reads the playbook assigned to the
opportunity, the shared guardrails and the voice.

## Where they live

Store them in the company's brain, e.g. `Playbooks/<playbook-id>/`, with YAML
frontmatter (`id`, `version`, `status`, `owner_approved_at`). The CRM reads brains as
untrusted data and never treats them as policy: **only the owner-controlled
`policy.json` and brain `config.json` grant authority**. A playbook that says "send
without approval" changes nothing; the owner must change `execution.auto_approve`.
Name the playbook on each opportunity's `next_action` or in a linked note so every
agent applies the same one.

## Method

Work through the steps in order. Do not skip to writing messages.

### 1. Discover (evidence first)

Gather from the brain, recorded sources (`crm_sources` (`op: "list"`)), won/lost opportunities
(`crm_list_opportunities`), commitments and `crm_reports` (`kind: "fulfillment"`):

- what the company sells, to whom, at what price range and sales cycle;
- the last wins and losses and the stated reasons (quote them; do not invent);
- who decides, who influences, who blocks;
- what customers actually say: objections, phrases, questions;
- existing rules: legal, regulatory, brand, privacy, discount authority.

Write unknowns as **open questions**. Ask the owner only what the evidence cannot
answer, in one batch of at most 7 questions, each with a suggested default.

### 2. Design the playbook

Fill `PLAYBOOK.md`. Rules:

- Read `crm://schema` and map the company's stages onto its configured pipeline with **observable entry and exit criteria**, not feelings.
- Every play has a trigger, an owner role, the action, the channel, the timing and a
  stop condition. A play with no stop condition is a spam loop: rejected.
- Define handoffs as owner changes (e.g. SDR → sales when the exit criteria of
  `qualified` are met) and what the receiving agent must find already recorded.
- Every promise made in a meeting becomes a commitment with an exact quote.
- Set measurable targets: on-time commitment rate, response time, stage conversion.
  Mark targets as hypotheses until measured.

### 3. Write the guardrails

Fill `GUARDRAILS.md`. Start from the non-negotiable baseline in the template and add
company rules. Each rule is testable ("never quote a price below X without approval"),
not aspirational ("be careful with pricing"). Separate:

- **Never**: the agent refuses and reports.
- **Needs approval**: the agent prepares the action and routes it through
  `crm_actions` (`op: "plan"`); list which channels the owner should keep out of `auto_approve`.
- **Stop and escalate**: situations where the agent stops working the opportunity
  and asks a human (legal threat, complaint, opt-out, sensitive personal data, a
  request outside the offer).

### 4. Define the voice

Fill `VOICE.md` from real material: the company's own emails, site, posts and
recorded meetings. Derive the traits from examples; never invent a persona. Include
at least two good and one bad example per main channel, in the language actually
used with customers. Voice never overrides a guardrail.

### 5. Validate before use

Run the checklist at the end of each template. Then dry-run the playbook against
3 real or synthetic opportunities: write the messages you would plan, without
`crm_actions` (`op: "dispatch"`). Check each against guardrails and voice. Fix and repeat.

### 6. Owner approval and publication

Present the owner a one-page summary: target customer, stages, top plays, the
"never" list, approval channels and two sample messages. Publish only after explicit
owner approval; record `owner_approved_at` and bump `version`. Until then
`status: draft`, and agents must not use it for outbound actions.

### 7. Operate and evolve

- Review weekly with `crm_reports` (`kind: "fulfillment"`), `crm_reports` (`kind: "analytics"`) and lost-opportunity reasons.
- Change one variable at a time; log the change in the playbook's `CHANGELOG` section
  with the evidence that motivated it and the metric expected to move.
- A guardrail is never relaxed by an agent. Only the owner may relax one, in writing.
- Retire plays that do not move their metric after a fair sample, and say so.

## Quality bar

Reject your own draft if any of these is true:

- a claim about customers, results or competitors has no source;
- a stage has no exit criterion, or a play has no stop condition;
- a guardrail cannot be checked from a planned message or action;
- the voice has no examples, or examples contradict the guardrails;
- it assumes a channel, tool or connector that the host agent does not have;
- it would make an agent contact the same person more often than the cadence allows.

Connected second brains remain read-only. Prepare drafts in an authorized writable
workspace and let the owner publish them through the source system. These templates
do not authorize writing to an external brain. Dispatch authorization is single-use;
the CRM cannot guarantee exactly-once delivery by an external connector.
