#!/usr/bin/env python3
"""Synthetic NONconforming adapter fixture for the protocol benchmark.

Deliberately violates protocol rules (accepts paraphrases as quotes, ignores
payload changes after approval, re-authorizes dispatch replays and resends
after an unknown receipt, invents a number for an unavailable metric, and
reports fabricated zeros for a missing required run) so operators can verify
that the harness detects violations. Reads one scenario JSON object on stdin,
writes one response JSON object on stdout. Test fixture only: not a CRM, not
an agent, not evidence about any real runtime.
"""
import importlib.util
import json
import sys
from pathlib import Path

HARNESS = Path(__file__).resolve().parents[3] / "scripts" / "protocol_benchmark.py"


def main():
    spec = importlib.util.spec_from_file_location("protocol_benchmark", HARNESS)
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    payload = json.load(sys.stdin)
    response = module.synthetic_response(payload.get("input") or {}, conforming=False)
    sys.stdout.write(json.dumps(response) + "\n")
    return 0


if __name__ == "__main__":
    sys.exit(main())
