#!/usr/bin/env python3
"""Synthetic conforming adapter fixture for the protocol benchmark.

Reads one scenario JSON object on stdin, writes one response JSON object on
stdout. This is a test fixture for scripts/protocol_benchmark.py, not a CRM,
not an agent, and not evidence about any real runtime. It delegates to the
harness's built-in synthetic logic so the fixture and the built-in adapter
cannot drift apart.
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
    response = module.synthetic_response(payload.get("input") or {}, conforming=True)
    sys.stdout.write(json.dumps(response) + "\n")
    return 0


if __name__ == "__main__":
    sys.exit(main())
