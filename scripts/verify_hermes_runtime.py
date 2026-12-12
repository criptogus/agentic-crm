#!/usr/bin/env python3
"""Enable the portable plugin and exercise the actual Hermes tool registry twice."""
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile

repo = Path(__file__).resolve().parents[1]
adapter = repo/'adapters'/'hermes'


def require(ok, reason):
    if not ok:
        raise ValueError(reason)


def exercise(call):
    args=dict(key='hermes-probe',opportunity=dict(title='Synthetic',stage='lead',currency='USD'))
    deal=call('crm_save_opportunity',args)['data']
    action=call('crm_actions',dict(op='plan',key='hermes-plan',plan=dict(
        opportunity_id=deal['value']['id'],channel='email',recipient='fixture@example.test',
        body='Synthetic only')))['data']['value']
    require(action['state']=='awaiting_approval','unexpected approval mode')
    response=call('crm_actions',dict(op='approve',key='self-approval',approve=dict(
        action_id=action['id'],payload_hash=action['payload_hash'],decision='approve',note='Fixture')))
    require(not response['ok'] and response['error']['code']=='forbidden','self approval')
    focused=call('crm_list_opportunities',dict(limit=1,output=dict(fields=['items.id'],max_bytes=512)))
    require(focused['data']['items']==[{'id':deal['value']['id']}],'unexpected projection')
    print(json.dumps(dict(id=deal['value']['id'],replayed=deal['replayed'])))


def main(binary):
    with tempfile.TemporaryDirectory(prefix='crm-hermes-real-') as tmp:
        root=Path(tmp).resolve()
        home=root/'profile'
        ws=root/'workspace'
        env=dict(PATH=str(Path(sys.executable).parent)+os.pathsep+os.environ['PATH'],
                 HOME=str(root),HERMES_HOME=str(home))
        def run(*cmd):
            p=subprocess.run(cmd,cwd=root,env=env,capture_output=True,text=True,timeout=180)
            require(p.returncode==0,'failed '+Path(cmd[0]).name+' '+Path(cmd[1]).name)
            return p.stdout
        run(binary,'setup','--workspace',ws,'--agents','hermes:sales','--profile','agent-full','--no-worker')
        installed=json.loads(run(sys.executable,adapter/'install.py','--workspace',ws,'--enable'))
        require(installed['status']=='enabled','activation failed')
        # Only the temporary parent process chooses the profile and fixture for the mutation.
        code = ('import sys;sys.path[:0]='+repr([str(adapter),str(repo/'scripts')])+
                ';from verify import probe;from verify_hermes_runtime import exercise;'
                'import json;print(json.dumps(probe("hermes","sales",exercise)))')
        sessions=[]
        for replay in (False,True):
            lines=run(sys.executable,'-c',code).splitlines()
            deal,status=map(json.loads,lines[-2:])
            require(deal['replayed'] is replay and status['approval_mode']=='approval','replay or policy mismatch')
            sessions.append((deal['id'],status))
        require(sessions[0]==sessions[1],'restart changed state')
        print(json.dumps(dict(sessions[0][1],restart=True,replay=True,self_approval_denied=True,
                              crm=run(binary,'version').strip(),production=False)))


if __name__=='__main__':
    main(Path(sys.argv[1]).resolve(strict=True))
