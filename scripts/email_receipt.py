#!/usr/bin/env python3
"""Convert a signed delivery event to a local CRM command. Use private pipes only."""
import hashlib
import json
import sys


def command(grant, event):
    action = grant['action']
    token = grant['dispatch_token']
    sha = lambda text: hashlib.sha256(text.encode('utf-8')).hexdigest()
    if not isinstance(token, str) or not token or action['payload']['channel'] != 'email':
        raise ValueError('missing original email dispatch')
    expected = dict(version=1, status='delivered', action_id=action['id'],
                    payload_hash=action['payload_hash'], token_sha256=sha(token))
    if (set(event) != set(expected) | {'receipt_ref', 'email_proof'}
            or type(event['version']) is not int
            or any(event[k] != v for k,v in expected.items())):
        raise ValueError('event does not match dispatch')
    for field, limit in [('receipt_ref',500), ('email_proof',1024)]:
        value=event[field]
        if not isinstance(value,str) or not value.strip() or value.strip()!=value or len(value.encode())>limit:
            raise ValueError('invalid delivery evidence')
    key = sha(json.dumps([action['id'],sha(token),event['receipt_ref']],separators=(',',':')))
    return dict(op='outcome',key='email-'+key,outcome=dict(action_id=action['id'],
                dispatch_token=token,outcome='delivered',receipt_ref=event['receipt_ref'],
                email_proof=event['email_proof']))


if __name__ == '__main__':
    try:
        raw=sys.stdin.buffer.read(1048577)
        if len(raw)>1048576:
            raise ValueError('oversized input')
        data=json.loads(raw)
        print(json.dumps(command(data['grant'],data['event'])))
    except (KeyError,ValueError,TypeError,AttributeError,RecursionError):
        sys.exit('Invalid or mismatched delivery input. Do not resend.')
