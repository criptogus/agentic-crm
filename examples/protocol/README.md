# Commitment & Receipt Protocol — examples

Fictional worked examples for the draft specification in
[`docs/PROTOCOL.md`](../../docs/PROTOCOL.md) (version 1.0.0-draft; the name is
proposed and pending the project owner's decision). Every person, address and
reference here is invented; addresses use `example.test`.

| File | Shows |
|---|---|
| [`cycle-delivered.json`](cycle-delivered.json) | One complete cycle: source → commitment (exact quote) → action → owner approval bound to the payload hash → single dispatch (including what a replay returns) → `delivered` receipt → commitment kept. |
| [`cycle-unknown.json`](cycle-unknown.json) | The same chain ending in an `unknown` receipt: the commitment stays open, a replacement dispatch is refused, and the required reconciliation is spelled out (CRP-17). |

## Checking the examples

Do not re-derive the rules by reading: run the mechanical checker
(standard library only). It recomputes each `payload_hash` (SHA-256 over
canonical JSON: keys sorted, no insignificant whitespace), verifies the
exact quote, approval binding and expiry, separation of duties, replay
`send_authorized: false`, and that `unknown` stays open with replacement
dispatch refused (CRP-1, CRP-2, CRP-5/6, CRP-11, CRP-14, CRP-16…CRP-18):

```sh
python3 scripts/crp_check.py examples/protocol/cycle-delivered.json \
  examples/protocol/cycle-unknown.json
python3 scripts/test_crp_check.py   # mutations: each broken rule must fail
```

Receipts are `evidence_level: "agent_reported"`: the agent reported the
outcome; no provider confirmed it. Reports must not describe that as
verified delivery (PROTOCOL.md section 9).
