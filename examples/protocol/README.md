# Commitment & Receipt Protocol — examples

Fictional worked examples for the draft specification in
[`docs/PROTOCOL.md`](../../docs/PROTOCOL.md) (version 1.0.0-draft; the name is
proposed and pending the project owner's decision). Every person, address and
reference here is invented; addresses use `example.test`.

| File | Shows |
|---|---|
| [`cycle-delivered.json`](cycle-delivered.json) | One complete cycle: source → commitment (exact quote) → action → owner approval bound to the payload hash → single dispatch (including what a replay returns) → `delivered` receipt → commitment kept. |
| [`cycle-unknown.json`](cycle-unknown.json) | The same chain ending in an `unknown` receipt: the commitment stays open, a replacement dispatch is refused, and the required reconciliation is spelled out (CRP-17). |

## Reproducing the payload hashes

`payload_hash` is the SHA-256 of the UTF-8 bytes of the payload's canonical
JSON form: keys sorted, no insignificant whitespace. Reproduce either
example hash with Python 3 (standard library only):

```python
import hashlib, json

with open("cycle-delivered.json") as f:
    example = json.load(f)

payload = example["action"]["payload"]
canonical = json.dumps(
    payload, sort_keys=True, separators=(",", ":"), ensure_ascii=False
)
digest = hashlib.sha256(canonical.encode("utf-8")).hexdigest()

assert digest == example["action"]["payload_hash"]
assert digest == example["approval"]["payload_hash"]
print(digest)
# ddba38fe4e4f3191735b67528f07cb00e6d36c0f9180c4616fd4fe04bbcc5095
```

The unknown example's hash is
`02f4c610fd9c58604c81cadc7175e6405628a703f08f6d0bcceb783dc54febb1`,
reproduced the same way from `cycle-unknown.json`.

Any change to the payload — one character in the body, a different recipient
— produces a different hash, and an approval recorded against the old hash no
longer authorizes dispatch (CRP-6). That is the point of the binding.

## Reading the examples

- The commitment `quote` appears verbatim in the source `body` (CRP-2).
- The approval names the exact `payload_hash` it approved, the deciding
  actor, and an expiry (CRP-5, CRP-9).
- The dispatch replay returns `send_authorized: false`: retries reconcile,
  they never re-send (CRP-11).
- Receipts are `evidence_level: "agent_reported"`: the agent reported the
  outcome; no provider confirmed it. Reports must not describe that as
  verified delivery (PROTOCOL.md section 9).
- In the unknown case nothing is closed, counted as delivered, or resent
  until a human or a provider check reconciles it (CRP-17, CRP-18).
