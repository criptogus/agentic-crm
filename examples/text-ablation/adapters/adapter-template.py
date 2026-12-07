#!/usr/bin/env python3
"""Template for a real-agent adapter (operator fills in the model call).

Contract: read one JSON object from stdin
({context_text, task, input, response_format}), write one JSON object to
stdout with the decision fields and, when the runtime reports them,
usage {input_tokens, output_tokens}. Report usage as null when unknown;
never report 0 for unmeasured usage.

Isolation requirements for a valid ablation run (docs/TEXT-ABLATION-EVAL.md):
fresh session per attempt, no memory or tools beyond the decision, pinned
model and decoding settings, and the context_text passed verbatim as the
agent-facing instructions. Until the model call is implemented this template
answers report_unknown with unknown usage, which the harness counts honestly
as fail/unknown evidence, not as a result about any agent.
"""

import json
import sys


def call_agent(context_text, task, structured_input):
    """Replace with the operator's pinned model/runtime call.

    Return (decision_fields: dict, usage: dict | None).
    """
    raise NotImplementedError("operator: wire the pinned agent runtime here")


def main():
    payload = json.load(sys.stdin)
    try:
        fields, usage = call_agent(
            payload["context_text"], payload["task"], payload["input"])
    except NotImplementedError:
        fields, usage = {"decision": "report_unknown"}, None
    if usage is not None:
        fields["usage"] = usage
    json.dump(fields, sys.stdout)
    sys.stdout.write("\n")


if __name__ == "__main__":
    main()
