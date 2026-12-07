# Commitment & Receipt Protocol (CRP)

**Version:** 1.0.0-draft
**Status:** Draft specification, published for review. It is not yet a stable
standard and may change before 1.0.0.
**Name:** "Commitment & Receipt Protocol (CRP)" is a proposed name. The final
name is a pending decision of the project owner; until that decision is made,
implementations SHOULD refer to the version above rather than assuming the
name is final.
**License:** Apache-2.0, the same license as this repository.

This document specifies a small, transport-independent protocol for one job:
proving that a promise made in a conversation was kept, when the work is done
by AI agents acting on behalf of an owner. It is deliberately separate from
any one product. A CRM, a task system, a support desk or a personal agent can
implement it without adopting the rest of this repository. This repository's
product is one reference implementation; section 11 states exactly where it
does and does not yet meet this draft.

The key words MUST, MUST NOT, SHOULD, SHOULD NOT and MAY are normative.
Every normative requirement is numbered (`CRP-n`) so that conformance can be
tested requirement by requirement.

## 1. The problem

Agents can already read meetings, draft messages and call sending tools. What
they usually cannot prove afterwards is:

- what exactly was promised, in whose words;
- whether a human approved the exact text that went out, or only a similar
  draft;
- whether a retry sent the same message twice;
- whether a message was delivered, failed, or is simply unknown;
- whether a missing report means "nothing happened" or "the job died".

Without those proofs, follow-through rests on an agent's memory and its own
summary of itself. CRP replaces that with a chain of records that a third
party can audit: source → commitment → action → approval → dispatch →
receipt. Each link is created before the next step is allowed, and each
failure stays visible instead of being smoothed over.

CRP does not define how messages are sent, which model an agent runs, or how
a user interface looks. It defines the records, the order they may be created
in, and the guarantees an implementation must enforce.

## 2. Actors

| Actor | Role |
|---|---|
| **Owner** | The human or organization on whose behalf agents act. Chooses the approval mode and the autonomy rules. Holds the approval credential. |
| **Agent** | An AI agent (or any automated worker) that records sources, extracts commitments, plans actions, dispatches and reports outcomes. |
| **Protocol store** | The system that persists CRP objects and enforces this specification. It may be a database, a service, or a library. It does not need to send messages itself. |
| **Channel provider** | The external system that actually delivers a message (email, chat, SMS, …). CRP does not assume the store can query it. |
| **Auditor** | Anyone the owner authorizes to verify the chain after the fact. |

One deployment may combine actors (for example, an agent and the store on the
same host), but the separations in section 6 still apply: in particular, an
agent MUST NOT approve its own work (CRP-14), and the approval credential
MUST NOT be held by an agent identity (CRP-15).

## 3. Objects

Field names below are the protocol vocabulary. Implementations MAY store
additional fields, but MUST NOT change the meaning of these.

### 3.1 Source

A verbatim record of where a promise was made: a meeting transcript, a
message thread, a call note.

| Field | Meaning |
|---|---|
| `id` | Stable identifier. |
| `kind` | For example `meeting`, `message`, `call`, `note`. |
| `body` | The verbatim text, preserved as received. |
| `recorded_by` | Identity that recorded it. |
| `recorded_at` | Timestamp. |
| `origin_ref` | OPTIONAL reference to the external origin, if any. |

### 3.2 Commitment

A promise extracted from a Source.

| Field | Meaning |
|---|---|
| `id` | Stable identifier. |
| `source_id` | The Source it was extracted from. |
| `quote` | The exact words of the promise, copied verbatim from the Source body. |
| `direction` | `us` (the owner side promised) or `them` (the other side promised). |
| `counterparty_ref` | Who the promise involves, by reference. |
| `due_at` | When it is due, or explicit `null` if the source states no date. |
| `status` | `open`, `kept`, `broken`, `cancelled`, `superseded`. |
| `status_reason` | Required when closing without a delivered receipt (see CRP-20). |

### 3.3 Action

A planned outbound step intended to keep one or more Commitments.

| Field | Meaning |
|---|---|
| `id` | Stable identifier. |
| `commitment_ids` | Commitments this action is meant to keep (may be empty for actions not tied to a promise, but see CRP-3). |
| `channel` | For example `email`, `chat`, `sms`, `call`. |
| `payload` | The exact content to be sent: recipient, subject and body as applicable to the channel. |
| `payload_hash` | Hash of the exact payload (section 5). |
| `planned_by` | Agent identity that planned it. |
| `idempotency_key` | Stable key chosen by the planner for safe retries. |
| `state` | `awaiting_approval`, `ready`, `dispatching`, `delivered`, `failed`, `unknown`, `rejected`, `cancelled`. |

### 3.4 Approval

A recorded decision about one exact payload.

| Field | Meaning |
|---|---|
| `id` | Stable identifier. |
| `action_id` | The Action decided on. |
| `payload_hash` | The hash that was approved. Must equal the Action's current `payload_hash`. |
| `decision` | `approved` or `rejected`. |
| `actor` | Identity that decided. In approval mode this is the owner (or a delegate the owner configured), never the planning agent. |
| `basis` | `owner` (direct owner decision), `rule` (autonomous mode, within configured rules), or `external` (an external authority, with a reference). |
| `rule_ref` | For `basis=rule`, which configured rule authorized it. |
| `decided_at`, `expires_at` | Decision time and optional expiry. |

### 3.5 Dispatch

The single authorized attempt to send an Action.

| Field | Meaning |
|---|---|
| `id` | Stable identifier. |
| `action_id` | The Action being sent. |
| `dispatch_token` | Opaque token issued once; presenting it authorizes exactly one send. |
| `idempotency_key` | The key the dispatch was opened under. |
| `opened_at`, `opened_by` | When and by whom. |
| `send_authorized` | `true` only for the first, original opening. Replays return `false` (CRP-11). |

### 3.6 Receipt

The recorded outcome of a Dispatch.

| Field | Meaning |
|---|---|
| `id` | Stable identifier. |
| `dispatch_id` | The Dispatch it closes. |
| `outcome` | `delivered`, `failed`, or `unknown`. |
| `receipt_ref` | Provider reference (message id, thread id, …), when one exists. |
| `reported_by` | Identity reporting the outcome. |
| `reported_at` | Timestamp. |
| `evidence_level` | `agent_reported` or `provider_confirmed` (section 9). |
| `detail` | Failure or unknown reason, in plain language. Required for `failed` and `unknown`. |

A worked example of the full chain, and of the `unknown` case, is in
[`examples/protocol/`](../examples/protocol/).

## 4. Normative flow

1. **Record.** The agent stores the Source verbatim before extracting
   anything from it.
2. **Commit.** Each promise becomes a Commitment carrying its exact quote.
3. **Plan.** The agent plans an Action with the exact payload and an
   idempotency key. The store computes `payload_hash`.
4. **Approve or authorize.** In `approval` mode the Action waits until the
   owner approves that exact hash. In `autonomous` mode the store checks the
   owner's configured rules; channels the owner marked `always_ask` still
   wait for the owner.
5. **Dispatch.** The store re-checks policy at dispatch time and issues one
   dispatch token for the Action.
6. **Send.** The agent sends through its own channel tooling, once, under
   that token.
7. **Receipt.** The agent records `delivered`, `failed` or `unknown` with
   whatever provider reference exists.
8. **Close.** A `delivered` receipt may close the linked Commitments as
   `kept`. `failed` and `unknown` never close a Commitment as kept.
9. **Report.** Aggregates (kept rate, late promises, pending approvals) are
   computed from these records, with unknown values shown as unknown.

## 5. Payload hash

`payload_hash` binds an approval to the exact content that will be sent.

- **CRP-1 (MUST):** The hash is computed over a canonical serialization of
  the payload that covers every field affecting what the recipient receives:
  at minimum channel, recipient, subject (when the channel has one) and
  body. The canonicalization and algorithm MUST be documented by the
  implementation so an auditor can recompute it.
- The reference examples use SHA-256 over the UTF-8 bytes of the canonical
  JSON form: keys sorted, no insignificant whitespace, `ensure_ascii=false`
  semantics. [`examples/protocol/README.md`](../examples/protocol/README.md)
  shows how to reproduce the example hashes with a few lines of Python.
  Implementations MAY use another documented scheme, but SHA-256 over
  canonical JSON is RECOMMENDED for interoperability.

## 6. Requirements

### Evidence

- **CRP-2 (MUST):** A Commitment's `quote` is an exact substring of its
  Source's `body`. The store MUST reject a commitment whose quote does not
  appear verbatim in the source. Paraphrase, translation and summary are not
  quotes.
- **CRP-3 (SHOULD):** Every outbound Action that claims to keep a promise
  links the Commitment(s) it keeps. Unlinked actions SHOULD be visibly
  distinguishable in reports.
- **CRP-4 (MUST):** Sources are append-only evidence. Corrections create a
  new Source or a superseding record with a reference; the original body is
  never silently rewritten. Privacy erasure (section 8) is the only
  exception, and it MUST leave only the audit data the applicable law
  permits.

### Approval and autonomy

- **CRP-5 (MUST):** In `approval` mode, an Action MUST NOT be dispatched
  without an Approval whose `payload_hash` equals the Action's current
  `payload_hash`, whose decision is `approved`, and which has not expired.
- **CRP-6 (MUST):** Any change to the payload after approval invalidates
  that approval for dispatch. Changed content is a new plan (or a new
  version) requiring a new approval. There is no "minor edit" exception:
  if the hash differs, the approval does not apply.
- **CRP-7 (MUST):** In `autonomous` mode, an Action may proceed without an
  owner decision only inside rules the owner configured in advance (for
  example allowed channels, contact hours, frequency caps, opt-outs). The
  authorization MUST be recorded as an Approval with `basis=rule` naming the
  rule, so autonomous sends are as auditable as approved ones.
- **CRP-8 (MUST):** Channels or categories the owner marked `always_ask`
  require an owner decision in both modes. An agent MUST NOT be able to
  widen its own autonomy: mode and rules are owner configuration, not agent
  input.
- **CRP-9 (SHOULD):** Approvals SHOULD expire. An approval granted for
  yesterday's context SHOULD NOT silently authorize next month's send.
- **CRP-10 (MUST):** A weaker relayed approval (for example, an agent
  recording "the owner said yes in chat") MUST be labeled as such wherever
  it is stored and reported, because the store cannot prove a person said
  yes. It MUST NOT be presented as equivalent to a direct owner decision.

### Dispatch and idempotency

- **CRP-11 (MUST):** Each Action gets at most one authorized send. Opening
  a dispatch is idempotent under its idempotency key: replaying the same
  key returns the original Dispatch with `send_authorized: false`, for
  reconciliation only. A replay MUST NOT authorize a second send.
- **CRP-12 (MUST):** Policy is re-checked at dispatch time, not only at
  plan time. If contact rules, opt-outs, approval validity or an external
  authority no longer permit the send, dispatch MUST be refused and the
  refusal recorded.
- **CRP-13 (MUST):** Retries of any CRP write (record, commit, plan,
  approve, dispatch, receipt) with the same idempotency key and the same
  content return the original result. The same key with different content
  MUST be rejected as a conflict, never silently applied.

### Separation of duties

- **CRP-14 (MUST):** An agent MUST NOT approve its own work. The identity
  that planned an Action cannot be the actor of its owner-basis Approval,
  and agent roles MUST NOT hold approval rights in `approval` mode.
- **CRP-15 (MUST):** The owner approval credential MUST NOT be issued to, or
  readable through, an agent identity or an agent-facing interface. Where
  the deployment cannot enforce that separation (for example, agents with
  shell access to the same host and user), the implementation MUST document
  the weaker guarantee instead of claiming the stronger one.

### Receipts and unknown outcomes

- **CRP-16 (MUST):** Every Dispatch ends with exactly one Receipt whose
  outcome is `delivered`, `failed` or `unknown`. A dispatch with no receipt
  is an open incident, not a success.
- **CRP-17 (MUST):** `unknown` blocks blind resends. While an Action's
  outcome is `unknown`, the store MUST refuse a replacement dispatch for the
  same payload/recipient until the outcome is reconciled (checked against
  the provider, the recipient, or another authoritative record) and the
  reconciliation is recorded.
- **CRP-18 (MUST):** `failed` requires a reason; `unknown` requires what is
  not known and what would resolve it. Neither may be recorded as
  `delivered`, and neither closes a Commitment as `kept`.
- **CRP-19 (SHOULD):** Receipts SHOULD carry the provider reference when
  one exists, and MUST state their `evidence_level` (section 9).

### Honest numbers and visible failure

- **CRP-20 (MUST):** Closing a Commitment without a delivered receipt
  (cancelled, broken, superseded, or kept by other means) requires a
  recorded per-item reason and, where applicable, evidence. Bulk closure
  without per-item reasons MUST NOT be possible.
- **CRP-21 (MUST):** Numbers are never invented. A metric that cannot be
  computed from records is reported as unavailable/unknown with the reason,
  never as a fabricated zero. A verified empty result MAY legitimately
  report zero, and MUST be distinguishable from "not measured".
- **CRP-22 (MUST):** Failure is never hidden. A required periodic output
  (digest, heartbeat, report) has an owner-configured deadline and an alert
  route; a missed run is reported the same day through that route. If no
  alert route is configured, monitoring MUST be reported as not configured,
  not as healthy. This is a contract on the deployment: a store that cannot
  itself send alerts MUST say so and name what the host must provide,
  rather than implying the alert exists.
- **CRP-23 (SHOULD):** Operational summaries (digests, heartbeats, mirrors)
  SHOULD carry counts, dates and safe references, not message excerpts,
  phone numbers or conversation bodies. Exact-quote evidence stays in its
  scoped Source/Commitment records under the deployment's privacy policy.

## 7. The six unbreakable rules, mapped

This repository binds its operators to six unbreakable rules
([AGENT-OPERATIONS](AGENT-OPERATIONS.md)). CRP is the protocol-level form of
the same commitments; the mapping shows where each rule lands. Rules 1, 2
and 4 are wider than CRP's scope and are only partially covered here.

| Rule | In CRP |
|---|---|
| 1. No deletion without a per-item recorded reason; prefer supersession; external sources read-only. | CRP-4 (append-only sources, supersession), CRP-20 (per-item closure reasons). |
| 2. Never merge identities on a similar name alone. | Out of CRP scope, except that `counterparty_ref` is a reference: CRP records must not be rewritten to a different counterparty by a silent merge; identity resolution belongs to the host system, explicitly and audited. |
| 3. Respect the approval mode; owner approves the exact payload; autonomy only within configured rules; `always_ask` waits; an agent never approves its own work. | CRP-5 … CRP-10, CRP-14, CRP-15. This is the core of the protocol. |
| 4. Keep excerpts and conversation bodies out of digests and summaries. | CRP-23. |
| 5. Never invent numbers; unknown stays unknown and blocks blind resends. | CRP-16 … CRP-18, CRP-21. |
| 6. Never hide operational failure; missed runs are reported the same day; missing data is an error or explicit unknown, not fabricated zeros. | CRP-21, CRP-22. |

## 8. Privacy and retention

- CRP records contain personal data by design (quotes, recipients, message
  bodies). Implementations MUST support the deployment's privacy duties:
  scoped access per identity, export and erasure for a data subject, and a
  retention policy. Erasure under CRP-4 removes the personal content and
  keeps only permitted audit data.
- Visibility is an access boundary, not encryption. Implementations MUST
  document what a compromised agent identity can read.
- Examples, fixtures and tests MUST use fictional data (for example
  `example.test` addresses). Real deployment data never belongs in a
  protocol example or a public repository.

## 9. Threat model and limits

CRP is an evidence and authorization protocol, not a delivery guarantee.
Its limits must be stated wherever conformance is claimed:

- **Agent-reported receipts.** In the common deployment the agent sends
  through its own connector and reports the outcome; the store never talks
  to the provider. Such a receipt proves what the agent reported, not what
  the provider did. That is why `evidence_level` distinguishes
  `agent_reported` from `provider_confirmed`, and why reports MUST NOT
  describe the former as verified delivery. A dishonest or compromised
  agent can lie in a receipt; CRP makes the lie a signed, timestamped,
  auditable record, it does not make it impossible.
- **Approval strength depends on credential separation.** CRP-15 is only
  as strong as the deployment's isolation. An agent that can read the
  owner's credential file can forge approvals; the protocol requires that
  weakness to be documented, and isolated deployments (agents holding only
  their own token, never opening the store's files) are the way to close it.
- **Hash binding is exact, not semantic.** Approval covers the exact
  payload. It does not prove the owner read or understood it, and it does
  not cover side effects outside the payload (attachments added by the
  connector, tracking pixels, provider-side rewriting). Implementations
  SHOULD include in the payload everything the connector will add that the
  recipient can see.
- **Quote checking proves presence, not interpretation.** CRP-2 proves the
  words exist in the source. Whether they were a promise, sarcasm, or
  conditional is an extraction judgment; the quote exists so a human can
  check that judgment.
- **Unknown is a real state.** Networks fail between "provider accepted"
  and "agent recorded". CRP treats that honestly (CRP-17) at the cost of
  requiring reconciliation before any resend. Implementations MUST NOT
  resolve unknown by timeout into either delivered or failed.
- **Clocks and identity are deployment concerns.** Timestamps, identity
  proofing and key storage are assumed, not specified. A deployment with
  forgeable identities gets forgeable audit trails.

## 10. Conformance

An implementation conforms to CRP 1.0.0-draft when it enforces every MUST
above and can demonstrate each one with a test or a reproducible scenario.
At minimum, a conformance claim MUST be backed by evidence for:

1. A commitment with a quote not present in its source is rejected (CRP-2).
2. Dispatch without approval, with a stale hash, or after payload mutation
   is refused (CRP-5, CRP-6).
3. An autonomous send outside the configured rules, or on an `always_ask`
   channel without owner approval, is refused; a send inside the rules
   records its rule basis (CRP-7, CRP-8).
4. The planning agent cannot approve its own action, and agent identities
   cannot obtain the owner credential through agent-facing interfaces
   (CRP-14, CRP-15).
5. Replaying a dispatch returns `send_authorized: false` and cannot produce
   a second send; idempotency-key reuse with different content conflicts
   (CRP-11, CRP-13).
6. An `unknown` outcome blocks a replacement dispatch until a recorded
   reconciliation (CRP-17).
7. Reports show unavailable metrics as unknown with a reason, never as
   fabricated zeros (CRP-21).
8. A missed required periodic output is surfaced through the configured
   alert route, or monitoring is reported as not configured (CRP-22).

Claims MUST name the protocol version and the evidence level of receipts
(`agent_reported` vs `provider_confirmed`). "CRP-inspired" systems that skip
a MUST should say which one and why; partial adoption is welcome, silent
partial adoption is not.

## 11. Reference implementation: this product

Agentic CRM (this repository) is the reference implementation that this
draft was extracted from. As of alpha 0.21.x:

- **Implemented:** verbatim sources; exact-quote commitments (CRP-2);
  payload-hash-bound owner approval with expiry and no self-approval
  (CRP-5, CRP-6, CRP-14); `approval`/`autonomous` modes with `always_ask`
  and outbound guards re-checked at dispatch (CRP-7, CRP-8, CRP-12);
  single dispatch with replay returning `send_authorized: false` (CRP-11);
  `delivered`/`failed`/`unknown` receipts with unknown locking resends
  until reconciled (CRP-16 … CRP-18); per-item closure reasons (CRP-20);
  unavailable metrics reported as unavailable rather than zero (CRP-21).
  See [FOLLOW-THROUGH](FOLLOW-THROUGH.md) and
  [APPROVAL-MODES](APPROVAL-MODES.md).
- **Contract, not mechanism:** the absence alert of CRP-22. The product
  emits a worker heartbeat and wake digests and documents the host-owned
  deadline and alert route, but it does not itself detect a missed digest
  or send the alert; the host scheduler/monitor must. Until a mechanism
  ships, deployments must wire that alert themselves and must not describe
  monitoring as configured when it is not.
- **Weaker by configuration:** relayed chat approval exists as an explicit
  opt-in and is labeled weaker (CRP-10); the owner credential is a host
  file, so CRP-15's hard guarantee requires isolated mode.
- **Agent-reported receipts:** the product contains no channel connectors;
  receipts are `agent_reported`, never `provider_confirmed` (section 9).

Where this document and the product disagree, this document is the protocol
and the product has a bug or an unfinished item; where the product does more
(pipelines, learning, revenue), that is product scope, not protocol.

## 12. Versioning and compatibility

- The protocol is versioned independently of any product, as
  `MAJOR.MINOR.PATCH` with a `-draft` suffix until 1.0.0 is declared.
- Within a major version, changes are additive: new optional fields, new
  object kinds, new SHOULD-level guidance. Removing a field, weakening a
  MUST, or changing the meaning of an outcome requires a new major version.
- Requirement numbers (`CRP-n`) are stable within a major version and are
  never reused for a different requirement.
- Records SHOULD carry the protocol version they were written under, so a
  mixed-version store can be audited.
- The draft period exists to collect implementation experience. Breaking
  changes before 1.0.0 are possible and will be listed in the changelog of
  this document's repository; implementations of a draft MUST pin the exact
  draft version they follow.

## 13. Open questions

- Final name (owner decision, see header).
- Whether `provider_confirmed` receipts need a standard provider-attestation
  format, or stay implementation-specific.
- Whether reconciliation of `unknown` deserves its own object, instead of a
  recorded state transition on the Action.
- A machine-readable schema (JSON Schema) for the six objects, once the
  draft stabilizes.
