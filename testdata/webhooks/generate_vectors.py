"""Synthetic fixtures; OpenSSL is independent of SDK verifier implementations."""
from pathlib import Path
import base64, hashlib, json, subprocess
root = Path(__file__).parent
stamp = '1794225600'
old, new = 'jw_demo_signing_old_not_a_credential', 'jw_demo_signing_new_not_a_credential'
def sign(body, secret, timestamp=stamp):
    msg = timestamp.encode('ascii') + b'.' + body
    out = subprocess.run(['openssl','dgst','-sha256','-mac','HMAC','-macopt','hexkey:'+secret.encode().hex(),'-binary'], input=msg, capture_output=True, check=True).stdout
    return out.hex()
def envelope(kind, data, eid='evt_synthetic_001'):
    return {'id':eid,'event_type':kind,'event_created_at':'2026-11-09T11:59:00Z','event_delivered_at':'2026-11-09T12:00:00Z','data':data,'future_envelope':{'nullable':None}}
def body(e, pretty=False):
    return (json.dumps(e,ensure_ascii=False,indent=2 if pretty else None,separators=None if pretty else (',',':'))+'\n').encode()
dept={'id':'dept_synthetic','name':'Fictional café 雪','created_at':'2026-11-01T00:00:00Z','updated_at':'2026-11-09T11:59:00Z','deleted_at':None,'future_data':None}
b=body(envelope('department.updated',dept),True)
vectors=[]
def vector(name, raw, secrets=(new,), sig=None, timestamp=stamp, now=1794225600, expect=True, error=None, event_type=None):
    vectors.append({'name':name,'body_base64':base64.b64encode(raw).decode(),'timestamp':timestamp,'signature':sig if sig is not None else sign(raw,new,timestamp),'secrets':list(secrets),'now_unix':now,'tolerance_seconds':300,'expect_valid':expect,'expected_error':error,'expected_event_type':event_type})
vector('department-unicode-null-pretty',b,event_type='department.updated')
vector('rotation-both-signatures',b,(old,new),sign(b,old)+','+sign(b,new),event_type='department.updated')
vector('rotation-old-only-configured',b,(old,),sign(b,old)+','+sign(b,new),event_type='department.updated')
vector('rotation-new-only-configured',b,(new,),sign(b,old)+','+sign(b,new),event_type='department.updated')
vector('wrong-secret',b,('jw_demo_wrong_not_a_credential',),expect=False,error='signature')
vector('whitespace-tamper',b.replace(b'\n',b' ',1),sig=sign(b,new),expect=False,error='signature')
vector('unicode-tamper',b.replace('雪'.encode(),'雨'.encode()),sig=sign(b,new),expect=False,error='signature')
vector('stale-timestamp',b,now=1794225901,expect=False,error='timestamp')
vector('future-timestamp',b,now=1794225299,expect=False,error='timestamp')
vector('timestamp-boundary-past',b,now=1794225900,event_type='department.updated')
vector('timestamp-boundary-future',b,now=1794225300,event_type='department.updated')
vector('timestamp-malformed',b,sig=sign(b,new),timestamp='not-a-timestamp',expect=False,error='timestamp')
vector('timestamp-overflow',b,sig=sign(b,new),timestamp='9'*200,expect=False,error='timestamp')
vector('signature-malformed',b,sig='not-hex',expect=False,error='signature')
vector('uppercase-not-contract',b,sig=sign(b,new).upper(),expect=False,error='signature')
vector('empty-list-element',b,sig=sign(b,new)+',',expect=False,error='signature')
vector('alternate-base64-not-contract',b,sig=base64.b64encode(bytes.fromhex(sign(b,new))).decode(),expect=False,error='signature')
unknown=body(envelope('future.synthetic.event',{'future':[None,0,False,{'unicode':'雪'}]},'evt_synthetic_unknown'))
vector('unknown-event',unknown,event_type='future.synthetic.event')
profile={'member':{'member_id':'member_synthetic','name':{'full_preferred_name':'Demo Person','given_name':'Demo','family_name':'Person'},'emails':[],'phones':[],'addresses':[],'department':None,'job_title':'Example role','employment_start_date':'2026-01-01','created_at':'2026-01-01T00:00:00Z','updated_at':'2026-11-09T11:59:00Z','future_member':None},'partner_settings':{'future_setting':None}}
vector('member-null-department',body(envelope('member.profile.updated',profile,'evt_synthetic_profile')),event_type='member.profile.updated')
vector('termination-scheduled',body(envelope('member.employment_state.termination_scheduled',{'member_id':'member_synthetic','effective_from':'2026-12-01'},'evt_synthetic_schedule')),event_type='member.employment_state.termination_scheduled')
vector('termination-canceled',body(envelope('member.employment_state.termination_canceled',{'member_id':'member_synthetic'},'evt_synthetic_cancel')),event_type='member.employment_state.termination_canceled')
vector('invalid-json-valid-signature',b'{not-json',expect=False,error='decode')
source={'fixture_version':1,'contract_id':'jw-hmac-sha256-hex-v1-source-observed','approval_status':'pending-api-owner-reconciliation','source_commit':'d0b7e60c4d00ae4b15c0a9308cd3c19435edf826','independent_signer':'openssl dgst -sha256 -mac HMAC -macopt hexkey:<synthetic literal UTF8 bytes> -binary','openssl_version':subprocess.check_output(['openssl','version'],text=True).strip(),'synthetic_only':True,'vectors':vectors}
(root/'webhook-vectors.json').write_text(json.dumps(source,indent=2,ensure_ascii=False)+'\n')
print(len(vectors),'vectors',hashlib.sha256((root/'webhook-vectors.json').read_bytes()).hexdigest())
