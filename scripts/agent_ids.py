"""Safe agent identifiers shared by credential creation and launch."""
import re

def valid_agent_id(value):
    return re.fullmatch(r'[A-Za-z0-9][A-Za-z0-9_.-]{0,63}', value) is not None
