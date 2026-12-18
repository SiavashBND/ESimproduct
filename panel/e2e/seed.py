import json,urllib.request,datetime
B='http://localhost:8080/api/v1'
def call(m,p,b=None,t=None,h={}):
    r=urllib.request.Request(B+p,method=m,data=json.dumps(b).encode() if b is not None else None,headers={'Content-Type':'application/json',**({'Authorization':'Bearer '+t} if t else {}),**h})
    try:
        with urllib.request.urlopen(r) as x: return json.loads(x.read() or 'null')
    except urllib.error.HTTPError as e: print(m,p,e.code,e.read()[:200]); return None
t=call('POST','/auth/login',{'email':'admin@example.com','password':'admin-pass-12345'})['access_token']
for n,e,r in [('علی رضایی','ali@example.com',['operator']),('سارا احمدی','sara@example.com',['viewer']),('مینا کریمی','mina@example.com',['operator'])]:
    call('POST','/users',{'full_name':n,'email':e,'password':'user-pass-12345','roles':r},t)
org=call('POST','/organizations',{'name':'شرکت نمونه','domain':'corp.example'},t)
mci=call('POST','/operators',{'name':'همراه اول','country':'IR','mcc_mnc':'43211'},t)
irc=call('POST','/operators',{'name':'ایرانسل','country':'IR','mcc_mnc':'43235'},t)
d1=call('POST','/devices',{'name':'GoIP-تهران','adapter':'mock','host':'10.0.0.5','port':80,'password':'mock-pass','model':'GoIP-4'},t)
d2=call('POST','/devices',{'name':'GoIP-شیراز','adapter':'mock','host':'10.0.0.6-down','port':80,'password':'mock-pass'},t)
call('POST',f"/devices/{d1['id']}/sync",None,t)
for i in range(3): call('POST',f"/devices/{d2['id']}/sync",None,t)
now=datetime.datetime.utcnow()
iso=lambda d:(now+datetime.timedelta(days=d)).strftime('%Y-%m-%dT00:00:00Z')
L=[('+989121110001','physical','active',mci['id'],-60,5),('+989121110002','physical','active',mci['id'],-30,120),('+989351110003','physical','suspended',irc['id'],-90,40),('+989351110004','physical','inactive',irc['id'],None,None)]
ids=[]
for m,ty,st,op,a,e in L:
    b={'msisdn':m,'type':ty,'status':st,'operator_id':op}
    if a is not None: b['activated_at']=iso(a)
    if e is not None: b['expires_at']=iso(e)
    ids.append(call('POST','/lines',b,t)['id'])
call('PATCH',f"/lines/{ids[0]}",{'port':{'device_id':d1['id'],'port_no':1}},t)
es=call('POST','/lines',{'iccid':'89980000000000000077','type':'esim','provider':'mock','provider_ref':'p-77','operator_id':mci['id'],'status':'active','expires_at':iso(200)},t)
call('POST',f"/lines/{es['id']}/sync",None,t)
for f,l,e in [('علی','رضایی','ali@corp.example'),('سارا','احمدی','sara@corp.example'),('مینا','کریمی','mina@corp.example')]:
    r=call('POST','/email/accounts',{'first_name':f,'last_name':l,'email':e,'organization_id':org['id']},t)
acc=call('GET','/email/accounts?q=sara',None,t)['items'][0]
call('POST',f"/email/accounts/{acc['id']}/suspend",None,t)
call('POST','/email/accounts',{'first_name':'x','last_name':'y','email':'bad@other.com'},t)
print('seeded')
