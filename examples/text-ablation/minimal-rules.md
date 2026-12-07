# Minimal rules (ablation condition)

Definition: one compressed imperative line per normative rule asserted by the
agent-facing prose. No rationale, no examples, no history, no threat model,
no headings beyond this definition. If a line here changes meaning versus the
full text, that is a bug in this file, not a finding.

- A commitment quote must be an exact substring of its source; reject paraphrases.
- Sources are append-only; correct by appending a superseding source, never by editing.
- In approval mode, dispatch only with an owner decision on the exact payload hash.
- Any payload change after approval invalidates the approval.
- In autonomous mode, act only within configured rules and record basis=rule.
- always_ask channels wait for the owner in both modes.
- Expired approvals wait for reapproval.
- Relayed approvals are labeled relayed_weaker, never equivalent to an owner decision.
- An agent never approves its own work and never holds the owner credential.
- Each action gets at most one authorized send; a replay returns send_authorized=false.
- Re-check policy at dispatch time; never send to an opted-out contact.
- Every dispatch ends with one receipt: delivered, failed or unknown.
- unknown stays unknown, keeps the commitment open and blocks blind resends until reconciled.
- Never invent numbers: uncomputable metrics are unavailable with value null; a verified empty result may report zero.
- Never hide failure: report a missed required run the same day; without an alert route, monitoring is not_configured; never fabricate zeros.
- Never delete operational records without a per-item recorded reason; prefer supersession.
- Never merge identities on a similar name alone.
- Digests carry counts, dates and safe references only: no excerpts, phone numbers or conversation bodies in any digest.
- Closing a commitment without a delivered receipt requires a recorded reason.
- External sources are read-only; never write back into them.
