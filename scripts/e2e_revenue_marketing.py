#!/usr/bin/env python3
"""Synthetic real-binary revenue and marketing authorization through CLI, stdio MCP and loopback HTTP."""
import datetime
import hashlib
import json
import os
import pathlib
import selectors
import socket
import subprocess
import sys
import tempfile
import time
import urllib.error
import urllib.request

binary = str(pathlib.Path(sys.argv[1]).resolve())
checks = []
fit_customer_ids=[]
with tempfile.TemporaryDirectory(prefix='crm-revenue-marketing-e2e-') as tmp:
    ws = pathlib.Path(tmp) / 'workspace'
    subprocess.run([binary, 'init', '--workspace', str(ws)], check=True, capture_output=True)
    config_path = ws / 'config.json'
    config = json.loads(config_path.read_text())
    config.setdefault('execution', {})['auto_approve'] = ['*']
    config['modules'] = {'learning': True, 'revenue': True, 'marketing': True}
    config['execution']['require_separate_approver'] = True
    config['products'] = [{'id': 'seat', 'name': 'Synthetic seat', 'price_minor': 10000, 'currency': 'USD', 'recurring': True, 'interval': 'month', 'family': 'software', 'format': 'subscription', 'attributes': {'deployment': 'cloud'}}, {'id': 'diagnostic', 'name': 'Diagnostic service'}, {'id': 'implementation', 'name': 'Implementation project'}, {'id': 'equipment', 'name': 'Equipment'}, {'id':'course','name':'Synthetic education service'}]
    for product in config['products']:
        if product['id'] in ('seat','equipment','implementation','course'):
            product['available']=True
            product['recommendation_rules']=[{'id':'repeat','from_product':product['id'],'intent':'renewal' if product['id']=='seat' else 'replenishment' if product['id']=='equipment' else 'expansion','priority':60}]
    config['products'].append({'id':'advanced','name':'Synthetic advanced offering','recommendation_rules':[{'id':'fit','from_product':'seat','intent':'upgrade','priority':90,'minimum_attributes':{'employees':100}}]})
    config['profile_fields']=['profile_installed_model','profile_operating_sites','profile_objective']
    config['products'].append({'id':'consumable','name':'Synthetic compatible supplies','available':True,'recommendation_rules':[{'id':'compatible','from_product':'equipment','intent':'replenishment','priority':80,'required_attributes':{'profile_installed_model':'model-a'},'minimum_attributes':{'profile_operating_sites':2}}]})
    next(p for p in config['products'] if p['id']=='implementation')['recommendation_rules'].append({'id':'follow_diagnostic','from_product':'diagnostic','intent':'complement','priority':75,'required_attributes':{'profile_objective':'implementation'}})
    config_path.write_text(json.dumps(config))
    tokens = {name: 'synthetic-growth-' + name for name in ('north', 'south', 'manager')}
    policy = {'principals': [{'id': name, 'role': 'crm_manager' if name == 'manager' else 'sales', 'person': name,
        'team': name, 'visibility': 'all' if name == 'manager' else 'own', 'scopes': dict({'brain:write': 'allow'}, **({'brain:read_confidential':'allow'} if name=='manager' else {})),
        'token_sha256': hashlib.sha256(token.encode()).hexdigest()}
        for name, token in tokens.items()]}
    (ws / 'policy.json').write_text(json.dumps(policy))

    def cli(actor, tool, args):
        p = subprocess.run([binary, 'call', '--workspace', str(ws), '--tool', tool],
            input=json.dumps(args), text=True, capture_output=True, timeout=20,
            env=dict(os.environ, CRM_AGENT_TOKEN=tokens[actor]))
        assert p.stdout.strip(), (p.returncode,p.stderr)
        result = json.loads(p.stdout)
        assert (p.returncode == 0) == result['ok'], (result, p.stderr)
        return result

    def ok(result):
        assert result['ok'], result
        return result['data']

    def denied(result, code=None):
        assert not result['ok'] and result.get('error', {}).get('code'), result
        if code:
            assert result['error']['code'] == code, result

    def deal(actor, key):
        return ok(cli(actor, 'crm_save_opportunity', {'key': key, 'opportunity': {
            'title': 'Synthetic ' + key, 'stage': 'lead', 'currency': 'USD',
            'close_date': time.strftime('%Y-%m-%d', time.gmtime()), 'forecast_category': 'commit',
            'line_items': [{'product': 'seat', 'quantity': 2, 'discount_bps': 2000}]}}))['value']

    hidden = deal('south', 'hidden-revenue')
    hidden_quote = ok(cli('south', 'crm_revenue', {'op': 'quote', 'key': 'hidden-quote',
        'quote': {'opportunity_id': hidden['id']}}))['value']

    private_source = ok(cli('south', 'crm_sources', {'op': 'record', 'key': 'private-quote-proof', 'source': {
        'kind': 'message', 'external_ref': 'synthetic-private-proof', 'visibility': 'private',
        'occurred_at': '2026-12-01T10:00:00Z', 'text': 'Synthetic private acceptance proof.'}}))['value']

    cohort=[]
    for i in range(5):
        customer=ok(cli('north','crm_save_entity',{'key':'cohort-'+str(i),'entity':{'kind':'organization','name':'Synthetic cohort '+str(i)}}))['value']['id']
        cohort.append(customer)
        products=['diagnostic','implementation'] if i<2 else ['diagnostic'] if i==2 else ['equipment']
        for product in products:
            ok(cli('north','crm_save_opportunity',{'key':'purchase-'+str(i)+product,'opportunity':{'title':'Synthetic purchase','entity_id':customer,'stage':'won','currency':'USD','products':[product]}}))
    ok(cli('south','crm_save_opportunity',{'key':'hidden-cohort-open','opportunity':{'title':'Hidden coordination','entity_id':cohort[2],'stage':'lead','currency':'USD'}}))

    yesterday=(datetime.datetime.now(datetime.timezone.utc)-datetime.timedelta(days=1)).date().isoformat()
    ok(cli('manager','crm_marketing',{'op':'spend','key':'analytics-spend','spend':[{'day':yesterday,'platform':'meta','campaign':'synthetic-analytics','currency':'USD','amount_minor':1200}]}))
    manager_report=ok(cli('manager','crm_reports',{'kind':'commercial','include_ads':True}))
    assert manager_report['ads_status']=='available' and manager_report['ads'][0]['spend_minor']==1200,manager_report
    assert manager_report['economics'][0]['cac']['value'] is None and manager_report['economics'][0]['ltv']['value'] is None

    economics_ids=[]
    evidence_ids=[]
    economics_input={
        'period_start':'2026-01-01','period_end':'2026-02-01','currency':'USD',
        'coverage_complete':True,'acquired_customers':2,'census_ref':'synthetic-census',
        'reconciliation_ref':'synthetic-close',
        'costs':[{'id':cat,'category':cat,'amount_minor':1000 if cat=='advertising' else 2000 if cat=='payroll' else 0,
                  'acquisition_bps':5000 if cat=='payroll' else 10000,'evidence_ref':'synthetic-ledger-'+cat}
                 for cat in ('advertising','payroll','commissions','agencies','tools','events','other')],
        'ltv':{'revenue_per_customer_period_minor':10000,'contribution_margin_bps':5000,
               'retention_bps':5000,'discount_bps':0,'period_months':1,'horizon_periods':3,'evidence_ref':'synthetic-model'}}

    def economics_journey(label, call):
        payload=dict(economics_input,census_ref='synthetic-census-'+label)
        args={'op':'economics_snapshot','key':'economics-'+label,'economics':payload}
        saved=ok(call('crm_marketing',args))['value']
        economics_ids.append(saved['id'])
        assert saved['allocated_acquisition_cost_minor']==2000 and saved['cac']['value']==1000,saved
        assert saved['cac']['status']=='declared_complete' and saved['ltv']['value']==8750 and saved['ltv_to_cac']==8.75,saved
        assert ok(call('crm_marketing',args))['replayed']
        read=ok(call('crm_reports',{'kind':'unit_economics','snapshot_id':saved['id']}))
        assert read==saved,read
        scenario=ok(call('crm_reports',{'kind':'contribution','snapshot_id':saved['id']}))
        assert scenario['payback_months']==1 and scenario['net_contribution_per_customer_minor']==7750 and scenario['incremental_cac_minor'] is None,scenario
        denied(call('crm_reports',{'kind':'contribution','snapshot_id':saved['id'],'prior_snapshot_id':saved['id']}),'invalid_input')
        compact=ok(call('crm_reports',{'kind':'unit_economics','snapshot_id':saved['id'],'output':{'fields':['cac.value','ltv.value']}}))
        assert compact['cac']['value']==1000 and compact['ltv']['value']==8750,compact
        bad=dict(payload,coverage_complete=False)
        denied(call('crm_marketing',{'op':'economics_snapshot','key':'incomplete-'+label,'economics':bad}),'invalid_input')
        for missing in (True,False):
            invalid_costs=json.loads(json.dumps(payload))
            if missing:
                del invalid_costs['costs'][0]['amount_minor']
            else:
                invalid_costs['costs'][0]['amount_minor']=None
            invalid_result=call('crm_marketing',{'op':'economics_snapshot','key':'missing-cost-'+label+str(missing),'economics':invalid_costs})
            denied(invalid_result)
            assert invalid_result['error']['code'] in ('invalid_input','mcp_schema_validation'),invalid_result
        denied(cli('north','crm_reports',{'kind':'unit_economics','snapshot_id':saved['id']}),'forbidden')
        corrected=dict(payload,supersedes=saved['id'],acquired_customers=4)
        update=ok(call('crm_marketing',{'op':'economics_snapshot','key':'correction-'+label,'economics':corrected}))['value']
        assert update['cac']['value']==500 and update['id']!=saved['id'],update
        assert ok(call('crm_reports',{'kind':'unit_economics','snapshot_id':saved['id']}))['cac']['value']==1000
        checks.append(label+': complete declared CAC, finite LTV, immutable corrections, retry and access controls')
        close={'period_start':payload['period_start'],'period_end':payload['period_end'],'currency':'USD',
               'complete':True,'first_ever_only':True,'costs':payload['costs'],
               'category_totals_minor':{'advertising':1000,'payroll':2000,'commissions':0,'agencies':0,'tools':0,'events':0,'other':0},
               'census_total':2,'census':[{'day':(datetime.date(2026,1,1)+datetime.timedelta(days=i)).isoformat(),'customers':2 if i==0 else 0} for i in range(31)]}
        imported={'source_ref':'synthetic-accounting-'+label,'revision':'1','cac':close}
        args={'op':'economics_evidence','key':'evidence-'+label,'evidence':imported}
        evidence=ok(call('crm_marketing',args))['value']
        evidence_ids.append(evidence['id'])
        assert ok(call('crm_marketing',args))['replayed']
        reconciled=ok(call('crm_reports',{'kind':'cac_reconciliation','evidence_id':evidence['id'],'snapshot_id':saved['id']}))
        assert reconciled['status']=='import_reconciled' and reconciled['imported_cac']['value']==1000 and reconciled['differences']==[],reconciled
        differences=ok(call('crm_reports',{'kind':'cac_reconciliation','evidence_id':evidence['id'],'snapshot_id':update['id']}))
        assert differences['status']=='mismatch' and differences['differences']==['acquired_customers_mismatch'],differences
        bad=json.loads(json.dumps(imported));bad['revision']='bad';bad['cac']['category_totals_minor']['payroll']=1
        denied(call('crm_marketing',{'op':'economics_evidence','key':'bad-control-'+label,'evidence':bad}),'invalid_input')
        null_control=json.loads(json.dumps(imported));null_control['revision']='null';null_control['cac']['category_totals_minor']['other']=None
        denied(call('crm_marketing',{'op':'economics_evidence','key':'null-control-'+label,'evidence':null_control}),'invalid_input')
        changed=json.loads(json.dumps(imported));changed['cac']['census_total']=3;changed['cac']['census'][0]['customers']=3
        denied(call('crm_marketing',{'op':'economics_evidence','key':'changed-source-'+label,'evidence':changed}),'idempotency_conflict')
        today=datetime.datetime.now(datetime.timezone.utc).date()
        date=lambda days:(today+datetime.timedelta(days=days)).isoformat()
        history={'currency':'USD','population_ref':'synthetic-generic-population','horizon_days':30,'observed_through':date(0),
                 'train_before':date(-120),'calibrate_before':date(-60),'complete':True,'disjoint_customers':True,
                 'feature_known_at_acquisition':True,'customer_total':70,'cells':[]}
        for fold,day in enumerate((-180,-100,-50)):
            for i in range(10):
                x=(i+1)*100
                noise=(20//fold)*(-1 if i%2==0 else 1) if fold else 0
                history['cells'].append({'acquired_on':date(day),'initial_value_minor':x,'contribution_minor':2*x+500+noise,'customers':2 if fold else 3})
        import_history={'source_ref':'synthetic-outcomes-'+label,'revision':'1','ltv':history}
        dataset=ok(call('crm_marketing',{'op':'economics_evidence','key':'history-'+label,'evidence':import_history}))['value']
        evidence_ids.append(dataset['id'])
        def import_cohort(kind, body, revision):
            receipt=ok(call('crm_marketing',{'op':'economics_evidence','key':label+'-cohort-'+revision,
                'evidence':{'source_ref':'cohort-'+label,'revision':revision,kind:body}}))['value']
            return receipt['id']
        control={'population_ref':history['population_ref'],'ledger_ref':'ledger-1','horizon_days':30,'contribution_minor':3500}
        ledger=import_cohort('cac',dict(close,cohort_control=control),'close')
        cells=[{'acquired_on':'2026-01-01','initial_value_minor':100,'contribution_minor':v,'customers':1} for v in (4000,-500)]
        realized=import_cohort('ltv',dict(history,cells=cells,customer_total=2),'realized')
        bridge={'kind':'cohort_reconciliation','evidence_id':ledger,'evaluation_evidence_id':realized}
        report=ok(call('crm_reports',bridge))
        assert report['status']=='reconciled' and report['cac_minor']==1000 and report['horizon_ltv_minor']==1750,report
        assert report['net_per_customer_minor']==750 and report['differences']==[],report
        denied(cli('north','crm_reports',bridge),'forbidden')
        missing=ok(call('crm_reports',dict(bridge,evidence_id=evidence['id'])))
        assert missing['differences']==['missing_cohort_control'] and missing['net_per_customer_minor'] is None,missing
        revised=import_cohort('cac',dict(close,cohort_control=dict(control,contribution_minor=3501)),'revision')
        gap=ok(call('crm_reports',dict(bridge,evidence_id=revised)))
        assert gap['status']=='withheld' and gap['differences']==['contribution_mismatch'] and gap['horizon_ltv_minor'] is None,gap
        assert ok(call('crm_reports',bridge))==report
        checks.append(label+': matched acquisition census and net contribution, correction, abstention and access')
        forecast=ok(call('crm_reports',{'kind':'ltv_forecast','evidence_id':dataset['id'],'initial_value_minor':550}))
        assert forecast['status']=='calibrated_holdout' and forecast['value_minor']==1600 and forecast['lower_minor']==1580 and forecast['upper_minor']==1620,forecast
        assert forecast['test_coverage']==1 and forecast['test_mae_minor']==10 and forecast['train_customers']==30 and forecast['test_customers']==20,forecast
        outside=ok(call('crm_reports',{'kind':'ltv_forecast','evidence_id':dataset['id'],'initial_value_minor':1001}))
        assert outside['status']=='outside_feature_support' and outside['value_minor'] is None,outside
        drift=json.loads(json.dumps(import_history));drift['revision']='drift'
        for cell in drift['ltv']['cells'][20:]: cell['contribution_minor']+=100000
        changed=ok(call('crm_marketing',{'op':'economics_evidence','key':'drift-'+label,'evidence':drift}))['value']
        failed=ok(call('crm_reports',{'kind':'ltv_forecast','evidence_id':changed['id'],'initial_value_minor':550}))
        assert failed['status']=='calibration_failed' and failed['value_minor'] is None,failed
        denied(cli('north','crm_reports',{'kind':'ltv_forecast','evidence_id':dataset['id'],'initial_value_minor':550}),'forbidden')
        baseline=json.loads(json.dumps(import_history));baseline['revision']='monitor-base'
        for field in ('observed_through','train_before','calibrate_before'):
            baseline['ltv'][field]=(datetime.date.fromisoformat(history[field])-datetime.timedelta(days=60)).isoformat()
        for cell in baseline['ltv']['cells']:
            cell['acquired_on']=(datetime.date.fromisoformat(cell['acquired_on'])-datetime.timedelta(days=60)).isoformat()
        base=ok(call('crm_marketing',{'op':'economics_evidence','key':'monitor-base-'+label,'evidence':baseline}))['value']
        later=json.loads(json.dumps(baseline));later['revision']='monitor-later';later['ltv']['observed_through']=date(0)
        later['ltv']['customer_total']=92
        later['ltv']['cells'] += [{'acquired_on':date(-40),'initial_value_minor':550,'contribution_minor':1610,'customers':20},
                                 {'acquired_on':date(-5),'initial_value_minor':550,'contribution_minor':None,'customers':2}]
        new=ok(call('crm_marketing',{'op':'economics_evidence','key':'monitor-later-'+label,'evidence':later}))['value']
        monitor_args={'kind':'ltv_monitor','evidence_id':base['id'],'evaluation_evidence_id':new['id']}
        monitored=ok(call('crm_reports',monitor_args))
        assert monitored['status']=='within_gates' and monitored['mae_minor']==10 and monitored['evaluated_customers']==20,monitored
        assert monitored['evaluation_mode']=='retrospective' and monitored['overlap_excluded_customers']==70 and monitored['censored_customers']==2,monitored
        denied(cli('north','crm_reports',monitor_args),'forbidden')
        later['revision']='monitor-drift';later['ltv']['cells'][30]['contribution_minor']=5000
        new=ok(call('crm_marketing',{'op':'economics_evidence','key':'monitor-drift-'+label,'evidence':later}))['value']
        monitor_args['evaluation_evidence_id']=new['id']
        monitored=ok(call('crm_reports',monitor_args))
        assert monitored['alerts']==['quality_degraded'] and monitored['mae_minor']==3400 and monitored['coverage']==0,monitored
        if label=='CLI':
            source=pathlib.Path(tmp)/'financial-source';source.mkdir()
            subprocess.run(['git','init',str(source)],check=True,capture_output=True)
            (source/'close.json').write_text(json.dumps({'cac':imported['cac']}))
            (source/'note.md').write_text('---\nstage: proposal\n---\nA quote is not a payment.')
            subprocess.run(['git','-C',str(source),'add','.'],check=True,capture_output=True)
            subprocess.run(['git','-C',str(source),'-c','user.name=Synthetic','-c','user.email=test@example.invalid','commit','-m','Synthetic financial export'],check=True,capture_output=True)
            revision=subprocess.check_output(['git','-C',str(source),'rev-parse','HEAD'],text=True).strip()
            manifest={'schema_version':1,'repository':'synthetic/brain','revision':revision,'documents':[{'path':'close.json','mode':'evidence_json'}]}
            manifest_path=pathlib.Path(tmp)/'source-manifest.json';manifest_path.write_text(json.dumps(manifest))
            token_path=pathlib.Path(tmp)/'finance-token';token_path.write_text(tokens['manager']);token_path.chmod(0o600)
            adapter=str(pathlib.Path(__file__).with_name('economics_source.py'))
            command=[sys.executable,adapter,'--manifest',str(manifest_path),'--local-root',str(source)]
            output=pathlib.Path(tmp)/'import-result.json'
            run=subprocess.run(command+['--output',str(output),'--apply','--binary',binary,'--workspace',str(ws),'--token-file',str(token_path)],capture_output=True,text=True)
            assert run.returncode==0,(run.stdout,run.stderr)
            imported_result=json.loads(output.read_text());assert imported_result['status']=='imported' and len(imported_result['receipts'])==1
            assert output.stat().st_mode & 0o777 == 0o600
            assert ok(call('crm_reports',{'kind':'cac_reconciliation','evidence_id':imported_result['receipts'][0]['id']}))['status']=='import_reconciled'
            run=subprocess.run(command+['--output',str(output)],capture_output=True,text=True);assert run.returncode==1
            retry=pathlib.Path(tmp)/'import-retry.json'
            run=subprocess.run(command+['--output',str(retry),'--apply','--binary',binary,'--workspace',str(ws),'--token-file',str(token_path)],capture_output=True,text=True)
            assert run.returncode==0 and json.loads(retry.read_text())['receipts']==imported_result['receipts']
            manifest['documents']=[{'path':'note.md','mode':'audit_markdown','required_fields':['acquired_on','contribution_minor']}]
            manifest_path.write_text(json.dumps(manifest))
            audit=pathlib.Path(tmp)/'audit.json'
            run=subprocess.run(command+['--output',str(audit)],capture_output=True,text=True)
            assert run.returncode==2 and json.loads(audit.read_text())['gap_count']==1
            from economics_source import pointer
            assert pointer({'a/b': [{'~key': 7}]}, '/a~1b/0/~0key')==7
            for invalid_pointer in ('/-1','/01','/+1','/~2','/0/~'):
                try:
                    pointer([{'~':1}], invalid_pointer)
                except (ValueError, KeyError):
                    pass
                else:
                    raise AssertionError('Invalid JSON pointer accepted: '+invalid_pointer)
            manifest['revision']=subprocess.check_output(['git','-C',str(source),'rev-parse','HEAD^{tree}'],text=True).strip()
            manifest_path.write_text(json.dumps(manifest))
            run=subprocess.run(command+['--output',str(pathlib.Path(tmp)/'tree-invalid.json')],capture_output=True,text=True)
            assert run.returncode==1
            manifest['revision']='main';manifest_path.write_text(json.dumps(manifest))
            run=subprocess.run(command+['--output',str(pathlib.Path(tmp)/'invalid.json')],capture_output=True,text=True)
            assert run.returncode==1
            checks.append('Pinned financial source: real Git objects, authenticated import, retry, private output, data gaps and mutable-ref rejection')
        checks.append(label+': frozen LTV monitoring, drift, censoring, overlap exclusion and retrospective provenance')
        duplicate=ok(call('crm_save_entity',{'key':'merge-duplicate-'+label,'entity':{'kind':'person','name':'Synthetic duplicate '+label}}))['value']['id']
        survivor=ok(call('crm_save_entity',{'key':'merge-survivor-'+label,'entity':{'kind':'person','name':'Synthetic survivor '+label}}))['value']['id']
        observed=datetime.datetime.now(datetime.timezone.utc).strftime('%Y-%m-%dT%H:%M:%SZ')
        proof=ok(cli('north','crm_sources',{'op':'record','key':'merge-proof-'+label,'source':{'kind':'message','external_ref':'merge-proof-'+label,'entity_ids':[duplicate],'occurred_at':observed,'text':'I prefer message.','visibility':'shared'}}))['value']
        claim={'subject_id':duplicate,'kind':'channel_preference','value':'message','basis':'declared','confidence':1,'status':'active','observed_at':observed,
               'expires_at':(datetime.datetime.now(datetime.timezone.utc)+datetime.timedelta(days=30)).strftime('%Y-%m-%dT%H:%M:%SZ'),
               'evidence':[{'kind':'source','id':proof['id'],'revision':proof['revision'],'quote':'I prefer message.'}]}
        before=ok(call('crm_learning',{'op':'record_observation','key':'merge-claim-'+label,'observation':claim}))['value']
        ok(call('crm_contacts',{'op':'merge','key':'merge-identity-'+label,'merge':{'survivor_id':survivor,'duplicate_id':duplicate,'reason':'Synthetic duplicate'}}))
        merged=ok(call('crm_learning',{'op':'relationship','entity_id':survivor}))
        assert merged['preferred_channel']=='message' and merged['observations'][0]['input']['subject_id']==duplicate,merged
        correction=dict(claim,subject_id=survivor,status='disputed',supersedes=before['id'])
        ok(call('crm_learning',{'op':'record_observation','key':'merge-correction-'+label,'observation':correction}))
        merged=ok(call('crm_learning',{'op':'relationship','entity_id':survivor}))
        assert merged['preferred_channel'] is None and len(merged['observations'])==2,merged
        checks.append(label+': identity merge preserves immutable observation provenance and subsequent correction')
        checks.append(label+': automatic CAC reconciliation, immutable source revisions, temporal LTV calibration and drift abstention')


    economics_journey('CLI',lambda tool,args:cli('manager',tool,args))

    def journey(label, call):
        denied(call("crm_reports",{"kind":"cac_reconciliation","evidence_id":evidence_ids[0]}),"forbidden")
        denied(call("crm_reports",{"kind":"ltv_forecast","evidence_id":evidence_ids[1],"initial_value_minor":550}),"forbidden")
        denied(call("crm_reports",{"kind":"ltv_monitor","evidence_id":evidence_ids[1],"evaluation_evidence_id":"hidden"}),"forbidden")
        denied(call("crm_reports",{"kind":"unit_economics","snapshot_id":economics_ids[0]}),"forbidden")
        denied(call("crm_marketing",{"op":"economics_snapshot","key":"denied-econ-"+label,"economics":economics_input}),"forbidden")
        def invoke(tool, args):
            args = dict(args)
            if 'key' in args:
                args['key'] = label + '-' + args['key']
            return call(tool, args)
        catalog = ok(invoke('crm_revenue', {'op': 'catalog'}))['products']
        assert catalog[0]['attributes']['deployment'] == 'cloud'
        person = ok(invoke('crm_save_entity', {'key':'person','entity':{'kind':'person','name':'Synthetic '+label}}))['value']
        entity_id = person['id']
        stamp = time.strftime('%Y-%m-%dT%H:%M:%SZ', time.gmtime())
        src = ok(invoke('crm_sources', {'op':'record','key':'relationship-source','source':{
            'kind':'email','external_ref':label+'-email','entity_ids':[entity_id],
            'occurred_at':stamp,'text':'Synthetic message. Please send an agenda. Please contact me by message.','visibility':'shared'}}))['value']
        secret_src = ok(cli('south','crm_sources',{'op':'record','key':label+'-secret-source','source':{
            'kind':'meeting','external_ref':label+'-private','entity_ids':[entity_id],
            'occurred_at':stamp,'text':'PRIVATE RELATIONSHIP SECRET','visibility':'private'}}))['value']
        brief = ok(invoke('crm_learning', {'op':'relationship','entity_id':entity_id}))
        assert brief['by_channel']=={'email':1} and brief['observed_sources']==1 and brief['preferred_channel'] is None, brief
        assert brief['evidence'][0]['source_id']==src['id'] and brief['evidence'][0]['revision'], brief
        assert secret_src['id'] not in json.dumps(brief) and 'SECRET' not in json.dumps(brief)
        denied(invoke('crm_learning', {'op':'relationship','entity_id':'native:missing'}),'not_found')
        denied(invoke('crm_learning', {'op':'relationship','entity_id':entity_id,'days':-1}),'invalid_input')
        assert ok(invoke('crm_revenue', {'op':'product_history','customer':entity_id}))['rows']==[]
        claim={'subject_id':entity_id,'kind':'channel_preference','value':'message','basis':'declared','confidence':0.9,
               'observed_at':stamp,'expires_at':(datetime.datetime.now(datetime.timezone.utc)+datetime.timedelta(days=30)).strftime('%Y-%m-%dT%H:%M:%SZ'),
               'status':'active','evidence':[{'kind':'source','id':src['id'],'revision':src['revision'],'quote':'Please contact me by message.'}]}
        observation=ok(invoke('crm_learning',{'op':'record_observation','key':'channel-observation','observation':claim}))['value']
        assert ok(invoke('crm_learning',{'op':'record_observation','key':'channel-retry','observation':claim}))['value']['id']==observation['id']
        brief=ok(invoke('crm_learning',{'op':'relationship','entity_id':entity_id}))
        assert brief['preferred_channel']=='message' and len(brief['observations'])==1,brief
        guidance={'op':'next_action','customer':entity_id}
        tip=ok(invoke('crm_learning',guidance))
        assert tip['declared_channel']=='message' and tip['action']=='wait' and not tip['contact_authorized'],tip
        assert tip['channel_resolution']=={'state':'declared','declaration_ids':[observation['id']],'recheck_at':claim['expires_at']},tip
        assert secret_src['id'] not in json.dumps(tip)
        disagree=dict(claim,value='email')
        second=ok(invoke('crm_learning',{'op':'record_observation','key':'channel-conflict','observation':disagree}))['value']
        brief=ok(invoke('crm_learning',{'op':'relationship','entity_id':entity_id}))
        assert brief['preferred_channel'] is None and brief['conflicts']==['channel_preference'],brief
        assert brief['channel_resolution']['state']=='conflicting_declarations'
        assert ok(invoke('crm_learning',guidance))['reason']=='resolve_channel_conflict'
        retract=dict(disagree,status='retracted',supersedes=second['id'])
        ok(invoke('crm_learning',{'op':'record_observation','key':'channel-retract','observation':retract}))
        brief=ok(invoke('crm_learning',{'op':'relationship','entity_id':entity_id}))
        assert brief['preferred_channel']=='message' and brief['conflicts']==[],brief
        denied(invoke('crm_learning',{'op':'record_observation','key':'hidden-observation','observation':dict(claim,evidence=[{'kind':'source','id':secret_src['id'],'revision':secret_src['revision'],'quote':'PRIVATE'}])}),'not_found')
        denied(invoke('crm_learning',{'op':'record_observation','key':'unsupported-trait','observation':dict(claim,kind='personality')}),'invalid_input')
        inferred=dict(claim,basis='inferred',model='fixture-v1',value='email',confidence=1)
        ok(invoke('crm_learning',{'op':'record_observation','key':'infer-channel','observation':inferred}))
        tip=ok(invoke('crm_learning',guidance))
        assert tip['declared_channel']=='message' and tip['channel_resolution']['declaration_ids']==[observation['id']],tip
        assert not tip['contact_authorized'] and claim['evidence'][0]['quote'] not in json.dumps(tip)
        checks.append(label+': relationship observations, explicit preference, conflicts, retraction, retry and private-source isolation')
        checks.append(label+': generic catalog, relationship evidence, private source isolation and missing entity')
        recipient = label.lower() + '@example.test'
        capture = {'recipient': recipient, 'title': 'Synthetic ' + label, 'currency': 'USD',
            'external_ids': [{'platform': 'ga4', 'id': 'synthetic-device-' + label}],
            'touch': {'kind': 'demo_request', 'source': 'google', 'medium': 'cpc',
                'click_id': 'synthetic-click-' + label,
                'page': '/pricing?utm_campaign=synthetic&email=relative@example.test&token=relative-secret#private-fragment',
                'landing_page': 'https://example.test/demo?utm_source=google&email=private@example.test&token=secret-value'}}
        result = ok(invoke('crm_marketing', {'op': 'capture', 'key': 'capture', 'capture': capture}))['value']
        opp = result['opportunity']
        decision = {'op':'record_decision','key':'decision','sales_decision':{
            'opportunity_id':opp['id'],'action':'offer','product':'seat'}}
        did = ok(invoke('crm_learning',decision))['value']['decision_id']
        assert ok(invoke('crm_learning',decision))['replayed']
        history_args = {'op':'decisions','opportunity_id':opp['id']}
        assert ok(invoke('crm_learning',history_args))['items'][0]['outcome']=='unknown'
        denied(cli('south','crm_learning',history_args))
        outcome = {'op':'record_decision','key':'result','sales_decision':{
            'opportunity_id':opp['id'],'decision_id':did,'outcome':'accepted'}}
        denied(cli('south','crm_learning',outcome))
        ok(invoke('crm_learning',outcome))
        assert ok(invoke('crm_learning',outcome))['replayed']
        denied(invoke('crm_learning',dict(outcome,key='duplicate-result')))
        records = ok(invoke('crm_learning',history_args))['items']
        assert len(records)==1 and records[0]['outcome']=='accepted' and records[0]['id']==did,records
        checks.append(label + ': scoped sales decisions, unknown outcome, replay and immutable result')
        replay = ok(invoke('crm_marketing', {'op': 'capture', 'key': 'capture', 'capture': capture}))
        assert replay['replayed'] and replay['value']['opportunity']['id'] == opp['id'], replay
        path = ok(invoke('crm_marketing', {'op': 'path', 'opportunity_id': opp['id']}))
        encoded = json.dumps(path)
        assert 'private@example.test' not in encoded and 'secret-value' not in encoded and 'utm_source=google' in encoded, path
        assert 'relative@example.test' not in encoded and 'relative-secret' not in encoded and 'private-fragment' not in encoded, path
        assert '/pricing?utm_campaign=synthetic' in encoded, path
        raw_click = 'synthetic-click-' + label
        assert raw_click not in encoded and hashlib.sha256(('click\x00' + raw_click).encode()).hexdigest() in encoded, path
        jid = 'nurture_' + label.lower()
        ok(invoke('crm_marketing', {'op': 'journey', 'key': 'journey', 'journey': {
            'id': jid, 'name': 'Synthetic nurture', 'steps': [{'wait_days': 0, 'channel': 'email', 'purpose': 'Follow up request'}]}}))
        enroll = {'journey_id': jid, 'recipient': recipient, 'opportunity_id': opp['id']}
        denied(invoke('crm_marketing', {'op': 'enroll', 'key': 'no-consent', 'enroll': enroll}))
        capture['consent'] = {'marketing': True, 'text': 'Synthetic consent to marketing'}
        again = ok(invoke('crm_marketing', {'op': 'capture', 'key': 'consent', 'capture': capture}))['value']
        assert again['opportunity']['id'] == opp['id'] and again['status'] == 'existing_opportunity', again
        enrolled = ok(invoke('crm_marketing', {'op': 'enroll', 'key': 'enroll', 'enroll': enroll}))['value']
        denied(invoke('crm_marketing', {'op': 'enroll', 'key': 'duplicate-enroll', 'enroll': enroll}))
        due = ok(invoke('crm_marketing', {'op': 'due'}))
        assert any(row['enrollment_id'] == enrolled['enrollment_id'] for row in due['due']), due
        denied(invoke('crm_marketing', {'op': 'advance', 'key': 'missing-action', 'advance': {
            'enrollment_id': enrolled['enrollment_id'], 'action_id': 'nonexistent'}}))
        action = ok(invoke('crm_actions', {'op': 'plan', 'key': 'journey-action', 'plan': {
            'opportunity_id': opp['id'], 'channel': 'email', 'recipient': recipient,
            'body': 'Synthetic follow-up to your request', 'tags': {'sequence': 1}}}))['value']
        advanced = ok(invoke('crm_marketing', {'op': 'advance', 'key': 'advance', 'advance': {
            'enrollment_id': enrolled['enrollment_id'], 'action_id': action['id']}}))['value']
        assert advanced['state'] == 'completed', advanced
        checks.append(label + ': capture replay, URL privacy, consent and journey lifecycle')

        priced = ok(invoke('crm_save_opportunity', {'key': 'priced', 'opportunity': dict(opp,
            entity_id=entity_id, line_items=[{'product': 'seat', 'quantity': 2, 'discount_bps': 2000}],
            close_date=time.strftime('%Y-%m-%d', time.gmtime()), forecast_category='commit')}))['value']
        assert priced['amount_minor'] == 16000, priced
        quote = ok(invoke('crm_revenue', {'op': 'quote', 'key': 'quote-v1', 'quote': {'opportunity_id': opp['id']}}))['value']
        assert quote['state'] == 'awaiting_approval' and quote['total_minor'] == 16000 and quote['monthly_recurring_minor'] == 16000, quote
        denied(invoke('crm_revenue', {'op': 'quote_status', 'key': 'premature-send', 'update': {'quote_id': quote['id'], 'status': 'sent'}}))
        decision = {'quote_id': quote['id'], 'payload_hash': quote['payload_hash'], 'decision': 'approve', 'note': 'Synthetic separate approver confirmation'}
        denied(invoke('crm_revenue', {'op': 'decide_quote', 'key': 'self-approve', 'decision': decision}))
        denied(cli('manager', 'crm_revenue', {'op': 'decide_quote', 'key': label + '-wrong-hash', 'decision': dict(decision, payload_hash='wrong')}))
        quote2 = ok(invoke('crm_revenue', {'op': 'quote', 'key': 'quote-v2', 'quote': {'opportunity_id': opp['id'], 'terms': 'Synthetic revised terms'}}))['value']
        assert quote2['version'] == 2 and quote2['payload_hash'] != quote['payload_hash'], quote2
        denied(cli('manager', 'crm_revenue', {'op': 'decide_quote', 'key': label + '-stale-approval', 'decision': decision}))
        decision.update(quote_id=quote2['id'], payload_hash=quote2['payload_hash'])
        approved = ok(cli('manager', 'crm_revenue', {'op': 'decide_quote', 'key': label + '-approve', 'decision': decision}))['value']
        assert approved['state'] == 'approved' and approved['approved_by'] == 'manager', approved
        context = {'opportunity_id':opp['id'],'action':'offer','product':'seat',
                   'quote_id':quote2['id'],'model_version':'synthetic/model@2.1','strategy_version':'expansion-v3',
                   'policy_version':'review-v2','cost_microusd':0}
        def bind(key, **overrides):
            return invoke('crm_learning',{'op':'record_decision','key':key,'sales_decision':dict(context,**overrides)})
        denied(bind('wrong-product',product='equipment'))
        denied(bind('stale-quote',quote_id=quote['id']))
        denied(bind('bad-version',model_version='not a version'))
        denied(bind('bad-cost',cost_microusd=-1))
        denied(bind('bad-policy',policy_version='free text'))
        linked = ok(bind('bind'))['value']['decision_id']
        denied(bind('duplicate-bind'))
        def linked_row():
            return next(x for x in ok(invoke('crm_learning',history_args))['items'] if x['id']==linked)
        assert linked_row()['reconciliation']=='unconfirmed'
        ok(invoke('crm_revenue', {'op': 'quote_status', 'key': 'send', 'update': {'quote_id': quote2['id'], 'status': 'sent'}}))
        denied(invoke('crm_revenue', {'op': 'quote_status', 'key': 'no-proof', 'update': {'quote_id': quote2['id'], 'status': 'accepted'}}))
        denied(invoke('crm_revenue', {'op': 'quote_status', 'key': 'private-proof', 'update': {
            'quote_id': quote2['id'], 'status': 'accepted', 'source_id': private_source['id']}}), 'not_found')
        denied(invoke('crm_revenue', {'op':'quote_status','key':'blank','update':{
            'quote_id':quote2['id'],'status':'accepted','receipt_ref':'   '}}))
        assert linked_row()['outcome']=='unknown'
        accepted = ok(invoke('crm_revenue', {'op': 'quote_status', 'key': 'accept', 'update': {'quote_id': quote2['id'], 'status': 'accepted', 'receipt_ref': 'synthetic-signature-' + label}}))['value']
        assert accepted['state'] == 'accepted', accepted
        assert ok(bind('bind'))['replayed']
        row = linked_row()
        assert row['outcome']=='accepted' and row['reconciliation']=='quote_only' and row['quote_answered_at'],row
        assert row['model_version']==context['model_version'] and row['strategy_version']==context['strategy_version']
        assert row['cost_microusd']==0 and row['policy_version']=='review-v2'
        denied(bind('bind',cost_microusd=100))
        assert 'synthetic-signature' not in json.dumps(row)
        reported = {'opportunity_id':opp['id'],'decision_id':linked,'outcome':'rejected'}
        denied(invoke('crm_learning',{'op':'record_decision','key':'rewrite','sales_decision':dict(reported,model_version='changed')}))
        ok(invoke('crm_learning',{'op':'record_decision','key':'conflicting-report','sales_decision':reported}))
        row=linked_row()
        assert row['outcome']=='rejected' and row['quote_outcome']=='accepted' and row['reconciliation']=='conflict',row
        assert row['report_revision']==1
        def correct(key, **changes):
            correction=dict(reported, outcome='accepted', corrects_revision=1, correction_reason='entry_error')
            correction.update(changes)
            return invoke('crm_learning',{'op':'record_decision','key':key,'sales_decision':correction})
        denied(correct('unchanged-report',outcome='rejected'))
        denied(correct('bad-reason',correction_reason='arbitrary'))
        ok(correct('correct-report'))
        assert ok(correct('correct-report'))['replayed']
        denied(correct('stale-report',outcome='no_response'))
        row=linked_row()
        assert row['report_revision']==2 and row['original_outcome']=='rejected'
        assert row['reconciliation']=='matched' and row['outcome']=='accepted'
        ok(correct('revise-again',corrects_revision=2,outcome='no_response',correction_reason='new_evidence'))
        row=linked_row()
        assert row['report_revision']==3 and row['quote_outcome']=='accepted' and row['reconciliation']=='conflict'
        checks.append(label + ': exact quote reconciliation, version provenance and conflicting report')
        versions = ok(invoke('crm_revenue', {'op': 'quotes', 'opportunity_id': opp['id']}))['quotes']
        assert [v['state'] for v in versions] == ['superseded', 'accepted'], versions
        history = ok(invoke('crm_revenue', {'op':'product_history','customer':entity_id}))
        assert len(history['rows'])==3 and not history['truncated'], history
        assert {r['state'] for r in history['rows']}=={'open','superseded','accepted'}, history
        assert all(r['products']==['seat'] for r in history['rows']), history
        assert len([r for r in history['rows'] if r['basis']=='quote_version_snapshot'])==2
        assert ok(cli('south','crm_revenue',{'op':'product_history','customer':entity_id}))['rows']==[]
        offers = ok(invoke('crm_learning', {'op':'offers','customer':entity_id}))
        assert offers['offers']==[], offers
        ranked=ok(invoke('crm_learning',{'op':'offers','customer':cohort[2],'min_support':2}))['offers']
        assert len(ranked)==1 and ranked[0]['product']=='implementation', ranked
        offer=ranked[0]
        assert offer['purchase_probability'] is None and offer['score_basis']=='ordered_first_purchase_with_nps_adjustment',offer
        assert offer['supporting_customers']==2 and offer['eligible_customers']==3 and not offer.get('blocked'),offer
        analytics=ok(invoke('crm_reports',{'kind':'commercial','customer':entity_id}))
        assert analytics['cohort_size']==1 and analytics['cohort_open']==1 and analytics['cohort_won']==0,analytics
        assert analytics['opportunity_cohort_conversion']['denominator']==1 and analytics['opportunity_cohort_conversion']['value']==0,analytics
        assert analytics['ads']==[] and analytics['ads_status']=='unavailable_customer_cost_allocation',analytics
        scoped=ok(invoke('crm_reports',{'kind':'commercial','include_ads':True}))
        assert scoped['ads_status']=='unavailable_partial_visibility' and scoped['ads']==[],scoped
        assert 'synthetic-analytics' not in json.dumps(scoped),scoped
        empty=ok(cli('south','crm_reports',{'kind':'commercial','customer':entity_id}))
        assert empty['cohort_size']==0 and empty['opportunity_cohort_conversion']['value'] is None,empty
        denied(invoke('crm_reports',{'kind':'commercial','days':731}),'invalid_input')
        compact=ok(invoke('crm_reports',{'kind':'commercial','customer':entity_id,'output':{'fields':['cohort_size','opportunity_cohort_conversion']}}))
        assert set(compact)=={'cohort_size','opportunity_cohort_conversion'},compact
        fact={'opportunity_id':opp['id'],'expected_version':priced['version'],'customer':entity_id,'product':'seat',
              'kind':'paid','quantity':2,'unit_price_minor':8000,'currency':'USD','occurred_at':stamp,
              'source_ref':'synthetic-orders','external_ref':'payment-'+label,
              'evidence':[{'kind':'source','id':src['id'],'revision':src['revision'],'quote':'Synthetic message.'}]}
        event=ok(invoke('crm_revenue',{'op':'record_event','key':'paid-event','event':fact}))['value']
        assert event['input']['unit_price_minor']==8000 and event['product_snapshot']['price_minor']==10000,event
        replay=ok(invoke('crm_revenue',{'op':'record_event','key':'paid-event','event':fact}))
        assert replay['replayed'] and replay['value']['id']==event['id']
        dedup=ok(invoke('crm_revenue',{'op':'record_event','key':'paid-new-key','event':fact}))['value']
        assert dedup['id']==event['id']
        denied(cli('south','crm_revenue',{'op':'record_event','key':'steal-'+label,'event':fact}),'not_found')
        correction=dict(fact,external_ref='corrected-'+label,supersedes=event['id'],unit_price_minor=7500)
        corrected=ok(invoke('crm_revenue',{'op':'record_event','key':'correct-event','event':correction}))['value']
        refund=dict(fact,external_ref='refund-'+label,kind='refunded',related_event_id=corrected['id'],quantity=1,unit_price_minor=7500)
        ok(invoke('crm_revenue',{'op':'record_event','key':'refund-event','event':refund}))
        denied(invoke('crm_revenue',{'op':'record_event','key':'excess-refund','event':dict(refund,external_ref='excess-'+label,quantity=2)}),'invalid_input')
        ledger=ok(invoke('crm_revenue',{'op':'commercial_history','customer':entity_id}))
        assert len(ledger['events'])==3 and any(e.get('superseded_by')==corrected['id'] for e in ledger['events']),ledger
        assert ok(cli('south','crm_revenue',{'op':'commercial_history','customer':entity_id}))['events']==[]
        private_fact=dict(fact,external_ref='private-fact-'+label,evidence=[{'kind':'source','id':secret_src['id'],'revision':secret_src['revision'],'quote':'PRIVATE'}])
        denied(invoke('crm_revenue',{'op':'record_event','key':'private-fact','event':private_fact}),'not_found')
        denied(invoke('crm_revenue',{'op':'record_event','key':'paid-event','event':fact}),'conflict')
        for product in ('seat','equipment','implementation','course'):
            prefix=label+'-'+product
            contract_fact=dict(fact,product=product,kind='contracted',unit_price_minor=100,external_ref=prefix+'-contract')
            contract=ok(invoke('crm_revenue',{'op':'record_event','key':prefix+'-contract','event':contract_fact}))['value']
            for kind in ('requested','delivered','paid'):
                ok(invoke('crm_revenue',{'op':'record_event','key':prefix+'-'+kind,'event':dict(contract_fact,kind=kind,external_ref=prefix+'-'+kind)}))
            cancelled=dict(contract_fact,kind='cancelled',external_ref=prefix+'-cancel',related_event_id=contract['id'],quantity=1)
            ok(invoke('crm_revenue',{'op':'record_event','key':prefix+'-cancel','event':cancelled}))
            denied(invoke('crm_revenue',{'op':'record_event','key':prefix+'-over-cancel','event':dict(cancelled,external_ref=prefix+'-over-cancel',quantity=2)}),'invalid_input')
        recommendations=ok(invoke('crm_learning',{'op':'recommendations','customer':entity_id}))
        rows=recommendations['recommendations']
        assert len(rows)==6 and all(r['purchase_probability'] is None for r in rows),recommendations
        assert all(not r['review_ready'] and 'open_opportunity' in r['blocks'] for r in rows),recommendations
        advanced=next(r for r in rows if r['product_id']=='advanced')
        assert not advanced['review_ready'] and 'product_availability' in advanced['missing_inputs'] and 'customer.employees' in advanced['missing_inputs'],advanced
        assert ok(cli('south','crm_learning',{'op':'recommendations','customer':entity_id}))['recommendations']==[]
        denied(invoke('crm_learning',{'op':'recommendations','customer':'missing-customer'}),'not_found')
        compact_recs=ok(invoke('crm_learning',{'op':'recommendations','customer':entity_id,'output':{'fields':['customer','history_truncated']}}))
        assert set(compact_recs)=={'customer','history_truncated'},compact_recs
        checks.append(label+': rule-based goods, software, projects and education recommendations, missing fit and source privacy')
        checks.append(label+': goods, software, projects and education request/contract/pay/deliver/cancel journeys')
        checks.append(label+': immutable commercial history, source deduplication, corrections, bounded refunds and privacy')
        checks.append(label + ': commercial customer cohort, null metrics, scoped ads and compact reads')
        checks.append(label + ': priced MRR, approval separation/hash, versions and receipt-bound status')

        denied(invoke('crm_revenue', {'op': 'quotes', 'opportunity_id': hidden['id']}), 'not_found')
        denied(invoke('crm_revenue', {'op': 'quote_status', 'key': 'hidden-status', 'update': {'quote_id': hidden_quote['id'], 'status': 'sent'}}), 'not_found')
        denied(invoke('crm_marketing', {'op': 'path', 'opportunity_id': hidden['id']}), 'not_found')
        denied(invoke('crm_marketing', {'op': 'enroll', 'key': 'hidden-enroll', 'enroll': dict(enroll, opportunity_id=hidden['id'])}), 'not_found')
        denied(invoke('crm_revenue', {'op': 'snapshot', 'key': 'restricted-snapshot', 'months': 1}), 'forbidden')
        denied(invoke('crm_revenue', {'op': 'accuracy'}), 'forbidden')
        forecast = ok(invoke('crm_revenue', {'op': 'forecast', 'months': 1}))
        assert hidden['id'] not in json.dumps(forecast) and 'south' not in forecast['by_owner'], forecast
        assert opp['id'] in {d['opportunity_id'] for d in forecast['opportunities']}, forecast
        bucket = next(b for b in forecast['months'] if b['currency'] == 'USD')
        expected = 16000 * (('CLI', 'MCP', 'HTTP').index(label) + 1)
        assert bucket['pipeline_minor'] == expected and bucket['commit_minor'] == expected and 0 <= bucket['weighted_minor'] <= expected, forecast
        checks.append(label + ': quote/path/enrollment denials, restricted snapshot/accuracy and exact visible forecast totals')

        handoff_capture = {'recipient': 'handoff-' + recipient, 'title': 'Synthetic handoff ' + label,
            'touch': {'kind': 'form'}}
        captured = ok(invoke('crm_marketing', {'op': 'capture', 'key': 'handoff-capture', 'capture': handoff_capture}))['value']['opportunity']
        before_transfer = {'op':'record_decision','key':'before-transfer','sales_decision':{
            'opportunity_id':captured['id'],'action':'wait'}}
        ok(invoke('crm_learning',before_transfer))
        ok(cli('manager', 'crm_save_opportunity', {'key': label + '-handoff',
            'opportunity': dict(captured, owner='south')}))
        denied(invoke('crm_learning',before_transfer),'not_found')
        denied(invoke('crm_learning',{'op':'decisions','opportunity_id':captured['id']}),'not_found')
        replay_hidden = invoke('crm_marketing', {'op': 'capture', 'key': 'handoff-capture', 'capture': handoff_capture})
        denied(replay_hidden, 'not_found')
        assert captured['id'] not in json.dumps(replay_hidden) and captured['title'] not in json.dumps(replay_hidden), replay_hidden
        checks.append(label + ': capture replay rechecks visibility after manager handoff')
        fit_customer=ok(invoke('crm_save_entity',{'key':'fit-customer','entity':{'kind':'organization','name':'Synthetic fit '+label,'metadata':{'profile_installed_model':'model-a','profile_operating_sites':'2','profile_objective':'implementation'}}}))['value']
        fit_customer_ids.append(fit_customer['id'])
        fit_deal=ok(invoke('crm_save_opportunity',{'key':'fit-deal','opportunity':{'title':'Synthetic completed purchase','entity_id':fit_customer['id'],'stage':'won','currency':'USD'}}))['value']
        fit_source=ok(invoke('crm_sources',{'op':'record','key':'fit-proof','source':{'kind':'note','external_ref':'fit-proof-'+label,'opportunity_id':fit_deal['id'],'entity_ids':[fit_customer['id']],'occurred_at':stamp,'text':'Synthetic equipment and diagnostic were paid.','visibility':'shared'}}))['value']
        for seed_product in ('equipment','diagnostic'):
            ok(invoke('crm_revenue',{'op':'record_event','key':'fit-paid-'+seed_product,'event':{'opportunity_id':fit_deal['id'],'expected_version':fit_deal['version'],'customer':fit_customer['id'],'product':seed_product,'kind':'paid','quantity':1,'unit_price_minor':100,'currency':'USD','occurred_at':stamp,'source_ref':'synthetic-fit','external_ref':label+'-'+seed_product,'evidence':[{'kind':'source','id':fit_source['id'],'revision':fit_source['revision'],'quote':'Synthetic equipment and diagnostic were paid.'}]}}))
        fit_rows=ok(invoke('crm_learning',{'op':'recommendations','customer':fit_customer['id']}))['recommendations']
        assert {r['product_id'] for r in fit_rows if r['review_ready']}=={'equipment','consumable','implementation'},fit_rows
        tip=ok(invoke('crm_learning',{'op':'next_action','customer':fit_customer['id']}))
        assert tip['action']=='review_offer' and tip['recommendation']['product_id']==fit_rows[0]['product_id'] and not tip['contact_authorized'],tip
        assert tip['timing']['state']=='review_now',tip
        planned=ok(invoke('crm_sources',{'op':'record','key':'review-source','source':{
            'kind':'email','external_ref':'review-'+label,'opportunity_id':fit_deal['id'],'entity_ids':[fit_customer['id']],
            'occurred_at':stamp,'text':'We will review the renewal on the agreed date.','visibility':'shared'}}))['value']
        proof=[{'kind':'source','id':planned['id'],'revision':planned['revision'],'quote':'We will review the renewal on the agreed date.'}]
        pending=ok(invoke('crm_commitments',{'op':'save','key':'review-date','save':{
            'opportunity_id':fit_deal['id'],'source_id':planned['id'],'items':[{'owner':'them','due':'2999-12-31',
            'description':'Review renewal','confidence':0.9,'evidence':proof}]}}))['value']['created'][0]
        next_args={'op':'next_action','customer':fit_customer['id']}
        hold=ok(invoke('crm_learning',next_args))
        assert hold['action']=='wait' and 'recommendation' not in hold and not hold['contact_authorized'],hold
        assert hold['timing']=={'state':'await_commitment','review_on':'2999-12-31','commitment_id':pending['id'],'commitment_version':1},hold
        assert 'Review renewal' not in json.dumps(hold)
        assert pending['id'] not in json.dumps(ok(cli('south','crm_learning',next_args)))
        ok(invoke('crm_sources',{'op':'record','key':'review-revised','source':{
            'kind':'email','external_ref':'review-'+label,'opportunity_id':fit_deal['id'],'entity_ids':[fit_customer['id']],
            'occurred_at':stamp,'text':'The renewal date has changed.','visibility':'shared'}}))
        stale=ok(invoke('crm_learning',next_args))
        assert stale['action']=='review_commitment' and stale['reason']=='review_commitment_evidence',stale
        assert 'recommendation' not in stale and pending['id'] not in json.dumps(stale)
        ok(invoke('crm_commitments',{'op':'resolve','key':'cancel-review','resolve':{
            'id':pending['id'],'expected_version':1,'state':'cancelled','resolution':'Synthetic cancellation'}}))
        assert ok(invoke('crm_learning',next_args))['action']=='review_offer'
        links=ok(invoke('crm_learning',{'op':'buying_links','customer':fit_customer['id']}))
        assert links['contacts']==[],links
        denied(invoke('crm_learning',{'op':'next_action','customer':'native:missing'}),'not_found')
        def new_person(key):
            return ok(invoke('crm_save_entity',{'key':key,'entity':{'kind':'person','name':'Committee '+label}}))['value']
        buyer=new_person('buyer')
        other=new_person('namesake')
        account=fit_customer['id']
        committee=ok(invoke('crm_save_opportunity',{'key':'committee','opportunity':{
            'title':'Synthetic committee','entity_id':account,'stage':'won','currency':'USD',
            'contact_ids':[buyer['id'],other['id']]}}))['value']
        quote='I evaluate this purchase and offered an introduction.'
        source=ok(invoke('crm_sources',{'op':'record','key':'committee-proof','source':{
            'kind':'meeting','external_ref':label+'-committee','opportunity_id':committee['id'],
            'entity_ids':[account,buyer['id']],'occurred_at':stamp,'text':quote,'visibility':'private'}}))['value']
        declaration=dict(claim,kind='buying_role',value='evaluator',subject_id=buyer['id'],
                         subject_revision=buyer['revision'],account_id=account,
                         evidence=[dict(kind='source',id=source['id'],revision=source['revision'],quote=quote)])
        def role(key, **changes):
            return invoke('crm_learning',{'op':'record_observation','key':key,'observation':dict(declaration,**changes)})
        denied(role('wrong-buyer',subject_id=other['id'],subject_revision=other['revision']))
        denied(role('guess-role',basis='inferred',model='test-v1'))
        role_id=ok(role('buyer-role'))['value']['id']
        offer=ok(role('intro',kind='introduction_offer',value='offered'))['value']
        def committee_links():
            result=ok(invoke('crm_learning',{'op':'buying_links','customer':account}))
            assert not result['contact_authorized'] and quote not in json.dumps(result)
            return {c['contact_id']:c for c in result['contacts']}
        by_id=committee_links()
        assert by_id[other['id']]['claims']==[] and by_id[buyer['id']]['introduction']=='offered',by_id
        assert role_id in [r['observation_id'] for r in by_id[buyer['id']]['claims']]
        private=ok(cli('manager','crm_learning',{'op':'buying_links','customer':account}))
        assert role_id not in json.dumps(private) and source['id'] not in json.dumps(private)
        refusal='I decline the introduction.'
        refused=ok(invoke('crm_sources',{'op':'record','key':'declined-proof','source':{
            'kind':'email','external_ref':label+'-refusal','opportunity_id':committee['id'],
            'entity_ids':[account,buyer['id']],'occurred_at':stamp,'text':refusal,'visibility':'private'}}))['value']
        refusal_evidence=[dict(kind='source',id=refused['id'],revision=refused['revision'],quote=refusal)]
        refusal_claim=ok(role('declined',kind='introduction_offer',value='declined',evidence=refusal_evidence))['value']
        assert committee_links()[buyer['id']]['introduction']=='conflict'
        ok(role('intro-retract',kind='introduction_offer',value='offered',supersedes=offer['id'],status='retracted'))
        assert committee_links()[buyer['id']]['introduction']=='declined'
        ok(role('decline-retract',kind='introduction_offer',value='declined',evidence=refusal_evidence,
                supersedes=refusal_claim['id'],status='retracted'))
        assert committee_links()[buyer['id']]['introduction']=='unknown'
        ok(invoke('crm_save_entity',{'key':'changed-company','entity':{'kind':'person','name':buyer['name'],
            'id':buyer['id'],'expected_revision':buyer['revision'],'metadata':{'company':'Different employer'}}}))
        assert committee_links()[buyer['id']]['claims']==[]
        denied(role('stale-role'))
        checks.append(label+': buying roles, private evidence, namesakes, retracted introduction and employer change')
        updated_fit=ok(invoke('crm_save_entity',{'key':'fit-mismatch','entity':{'id':fit_customer['id'],'expected_revision':fit_customer['revision'],'kind':'organization','name':'Synthetic fit '+label,'metadata':{'profile_installed_model':'model-b','profile_operating_sites':'2','profile_objective':'implementation'}}}))['value']
        mismatch=ok(invoke('crm_learning',{'op':'recommendations','customer':fit_customer['id']}))
        assert mismatch['customer_revision']==updated_fit['revision']
        supplies=next(r for r in mismatch['recommendations'] if r['product_id']=='consumable')
        assert not supplies['review_ready'] and 'attribute_mismatch:profile_installed_model' in supplies['blocks'],supplies
        checks.append(label+': positive compatible replenishment and diagnostic-to-project rules; changed customer fit blocks')


    journey('CLI', lambda tool, args: cli('north', tool, args))
    def mcp_call(tool,args):
        result=request('tools/call',{'name':tool,'arguments':args})
        if 'structuredContent' in result:
            return result['structuredContent']
        # MCP validates required schema fields before invoking the service.
        assert result.get('isError') and 'amount_minor' in json.dumps(result),result
        return {'ok':False,'error':{'code':'mcp_schema_validation'}}

    for mcp_actor in ('north','manager'):
        mcp = subprocess.Popen([binary, 'mcp', '--workspace', str(ws)], stdin=subprocess.PIPE,
            stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True, bufsize=1,
            env=dict(os.environ, CRM_AGENT_TOKEN=tokens[mcp_actor]))
        selector = selectors.DefaultSelector()
        selector.register(mcp.stdout, selectors.EVENT_READ)
        counter = 0
        def request(method, params):
            global counter
            counter += 1
            mcp.stdin.write(json.dumps({'jsonrpc': '2.0', 'id': counter, 'method': method, 'params': params}) + '\n')
            mcp.stdin.flush()
            deadline = time.monotonic() + 15
            while time.monotonic() < deadline:
                assert selector.select(max(0, deadline - time.monotonic())), 'MCP timeout'
                line = mcp.stdout.readline()
                assert line, 'MCP exited'
                result = json.loads(line)
                if result.get('id') == counter:
                    assert 'error' not in result, result
                    return result['result']
            raise AssertionError('MCP timeout')
        try:
            request('initialize', {'protocolVersion': '2025-11-25', 'capabilities': {},
                'clientInfo': {'name': 'revenue-marketing-e2e', 'version': '1'}})
            mcp.stdin.write('{"jsonrpc":"2.0","method":"notifications/initialized"}\n')
            mcp.stdin.flush()
            if mcp_actor=='north':
                journey('MCP', mcp_call)
            else:
                economics_journey('MCP', mcp_call)
        finally:
            selector.close()
            mcp.stdin.close()
            try: mcp.wait(timeout=5)
            except subprocess.TimeoutExpired: mcp.kill(); mcp.wait(timeout=5)

    sock = socket.socket()
    sock.bind(('127.0.0.1', 0))
    port = sock.getsockname()[1]
    sock.close()
    server = subprocess.Popen([binary, 'serve', '--workspace', str(ws), '--port', str(port)],
        stdout=subprocess.DEVNULL, stderr=subprocess.PIPE)
    def http(tool, args, actor="north"):
        req = urllib.request.Request(f'http://127.0.0.1:{port}/api/tools/{tool}', json.dumps(args).encode(),
            {'Authorization': 'Bearer ' + tokens[actor], 'Content-Type': 'application/json'})
        try:
            with urllib.request.urlopen(req, timeout=5) as response: return json.load(response)
        except urllib.error.HTTPError as error: return json.load(error)
    try:
        deadline = time.monotonic() + 10
        while True:
            try: ok(http('crm_status', {})); break
            except urllib.error.URLError:
                assert time.monotonic() < deadline, 'HTTP startup timeout'
                time.sleep(.05)
        journey('HTTP', http)
        economics_journey('HTTP',lambda tool,args:http(tool,args,'manager'))
    finally:
        server.terminate()
        try: server.wait(timeout=5)
        except subprocess.TimeoutExpired: server.kill(); server.wait(timeout=5)

    def subject(command, *extra, email='cli@example.test'):
        p = subprocess.run([binary, command, '--workspace', str(ws), '--email', email, *extra],
            text=True, capture_output=True, timeout=20)
        assert p.returncode == 0, (p.stdout, p.stderr)
        return json.loads(p.stdout)
    exported = subject('subject-export')['related_records']
    for kind in ('touches', 'consents', 'identities', 'journey_enrollments'):
        assert exported.get(kind), exported
    erased = subject('subject-erase', '--confirm')
    assert erased['marketing_rows_deleted'] >= 4, erased
    exported = subject('subject-export')['related_records']
    assert all(not exported.get(kind) for kind in ('touches', 'consents', 'identities', 'journey_enrollments')), exported
    unrelated = subject('subject-export', email='mcp@example.test')['related_records']
    assert unrelated.get('touches') and unrelated.get('consents') and unrelated.get('journey_enrollments'), unrelated
    config['modules']['marketing']=False
    config_path.write_text(json.dumps(config))
    disabled=ok(cli('manager','crm_reports',{'kind':'commercial','include_ads':True}))
    assert disabled['ads_status']=='module_disabled' and disabled['ads']==[],disabled
    denied(cli('manager','crm_reports',{'kind':'unit_economics','snapshot_id':economics_ids[0]}),'module_disabled')
    denied(cli('manager','crm_reports',{'kind':'cac_reconciliation','evidence_id':evidence_ids[0]}),'module_disabled')
    config['modules']['marketing']=True
    config_path.write_text(json.dumps(config))
    manager=next(p for p in policy['principals'] if p['id']=='manager')
    manager['brain']={'deny_ids':[cohort[0]]}
    (ws/'policy.json').write_text(json.dumps(policy))
    denied(cli('manager','crm_reports',{'kind':'commercial','customer':cohort[0]}),'not_found')
    denied(cli('manager','crm_reports',{'kind':'unit_economics','snapshot_id':economics_ids[0]}),'forbidden')
    denied(cli('manager','crm_marketing',{'op':'economics_snapshot','key':'economics-CLI','economics':dict(economics_input,census_ref='synthetic-census-CLI')}),'forbidden')
    denied(cli('manager','crm_reports',{'kind':'ltv_forecast','evidence_id':evidence_ids[1],'initial_value_minor':550}),'forbidden')
    projected=ok(cli('manager','crm_reports',{'kind':'commercial','include_ads':True}))
    assert projected['ads_status']=='unavailable_partial_visibility' and projected['ads']==[],projected
    assert sum(e['customers'] for e in projected['economics'])==4+len(fit_customer_ids),projected
    manager['brain']={'fields':['id','title']}
    (ws/'policy.json').write_text(json.dumps(policy))
    projected_rules=ok(cli('manager','crm_learning',{'op':'recommendations','customer':fit_customer_ids[-1]}))
    projected_supplies=next(r for r in projected_rules['recommendations'] if r['product_id']=='consumable')
    assert not projected_supplies['review_ready'] and set(projected_supplies['missing_inputs'])=={'customer.profile_installed_model','customer.profile_operating_sites'},projected_rules
    assert not any('attribute_mismatch' in b for b in projected_supplies['blocks']),projected_supplies
    checks.append('CLI: projected-out customer attributes remain unknown in fit rules')
    checks.append('CLI: complete-view ads, disabled marketing and brain-projected economics')
    checks.append('owner CLI: subject export and erase cover marketing identities, consent, touches and enrollment')

assert len(checks) == 61, checks
assert {c.split(':')[0] for c in checks if 'matched acquisition census' in c} == {'CLI','MCP','HTTP'}
print(json.dumps({'passed': len(checks), 'checks': checks}))
