# Agent evals

Labeled synthetic fixtures for evaluating an agent runtime against the CRM
contract — not against a live customer environment.

`transcript-cases.json` gives verbatim synthetic transcripts plus the
extraction the contract expects:

- every commitment carries an `exact quote` present verbatim in the source
  text (`crm_commitments` rejects fabricated evidence with `ErrEvidence`);
- the call record uses `op=call` on `crm_sources` with a valid `outcome`;
- rubric scores cite source quotes (`crm_learning` `op=review`).

A replayer agent should, per case: `crm_sources op=record` the transcript,
`crm_commitments op=save` the expected commitments (using the labeled quotes),
`crm_sources op=call` the outcome, and `crm_learning op=review` the rubric.
Pass = all writes accepted and `crm_sources op=calls call_id=<id>` returns the
commitments joined to the call.

Fixture tests validate the CRM contract only; they do not prove a user's live
agent extracts correctly. Report actual outcomes per case.
