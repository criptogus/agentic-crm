#!/usr/bin/env python3
"""Read-only portable client probe. Run with the selected Hermes Python."""
import argparse
import json
import os
from pathlib import Path
import sys


def require(ok, reason):
    if not ok:
        raise ValueError(reason)


def dispatch(tool, arguments):
    from tools.registry import registry
    result = registry.dispatch(tool, arguments)
    if isinstance(result, str):
        result = json.loads(result)
    if 'ok' not in result and ('result' in result or 'error' in result):
        result = result['error'] if 'error' in result else result['result']
        if isinstance(result, str):
            result = json.loads(result)
    require(isinstance(result, dict) and 'ok' in result, 'unexpected registry response')
    return result


def probe(agent, role, journey=None):
    from tools.mcp.manager import discover_mcp_tools
    from tools.mcp.runtime import shutdown_mcp_servers
    from tools.mcp.transport import _load_mcp_config
    home = Path(os.environ['HERMES_HOME'])
    require(home.is_absolute(), 'absolute HERMES_HOME required')
    target = home.resolve()/'plugins'/'agentic-crm'
    config = _load_mcp_config().get('agentic-crm', {})
    require(config.get('command') == 'python3' and config.get('args') == [str(target/'bridge.py')]
            and config.get('env', {}).get('PLUGIN_ROOT') == str(target),
            'portable bridge absent or shadowed')
    try:
        names = discover_mcp_tools(['agentic-crm'])
        def call(name, args):
            match = [n for n in names if n.endswith('__'+name)]
            require(len(match)==1, 'missing or ambiguous tool')
            return dispatch(match[0],args)
        session = call('crm_status', {})
        require(session['ok'], 'session unavailable')
        identity = session['data']['whoami']
        require(identity['actor']==agent and identity['role']==role and role not in ('worker','approver'),
                'unexpected identity')
        caps = call('crm_status', {'section':'capabilities'})
        require(caps['ok'], 'capabilities unavailable')
        crm_tools = [n for n in names if '__crm_' in n]
        result = dict(connected=True, registry_entries=len(names), tools=len(crm_tools), identity_checked=True,
                      approval_mode=caps['data']['approval_policy']['mode'], model_session=False)
        if journey:
            journey(call)
        return result
    finally:
        shutdown_mcp_servers()


if __name__ == '__main__':
    parser = argparse.ArgumentParser()
    parser.add_argument('--agent',required=True)
    parser.add_argument('--role',required=True)
    args = parser.parse_args()
    try:
        print(json.dumps(probe(args.agent,args.role)))
    except Exception as exc:
        print(json.dumps(dict(connected=False, error=type(exc).__name__,
            hint='Check the selected profile, enabled portable plugin, native name conflicts, Hermes MCP dependencies and identity.')))
        sys.exit(1)
