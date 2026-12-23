"""Read-only public site checks, including Google handoff without authenticating."""
from urllib.parse import urlsplit,parse_qs
import re,sys,subprocess,json
origin=sys.argv[1] if len(sys.argv)>1 else None
if origin and origin!="d1rptvmfjf9to0.cloudfront.net" and not re.fullmatch(r'fe3dr-production-\d+\.ap-south-1\.elb\.amazonaws\.com',origin): raise SystemExit('Unexpected origin')
def request(host,path,code):
 args=['curl','-sS','--max-time','20','-w','\n%{http_code}\n%{redirect_url}']
 if origin and host not in ("login.fe3dr.com","www.fe3dr.com"):args+=['--connect-to',f'{host}:443:{origin}:443']
 body,status,redirect=subprocess.check_output([*args,'https://'+host+path]).rsplit(b'\n',2)
 assert status.decode()==str(code),(host,path.split('?')[0],status)
 return body.decode(),urlsplit(redirect.decode())
clients=set()
for host,title in [('fe3dr.com','Fe3dr - Homemade Food'),('vendors.fe3dr.com','Fe3dr Vendor Portal'),('delivery.fe3dr.com','Fe3dr Delivery')]:
 html,_=request(host,'/',200)
 assert '<title>'+title in html,host
 assets=re.findall(r'(?:href|src)="(/assets/[^"]+\.(?:js|css))"',html)
 assert assets
 for asset in assets:
  body,_=request(host,asset,200)
  assert len(body)>100 and '<!doctype' not in body[:80].lower(),asset
 assert '<title>'+title in request(host,'/login',200)[0]
 request(host,'/internal/users/upsert',404)
 request(host,'/bff/auth/session',401)
 request(host,'/bff/auth/csrf',200)
 request(host,'/bff/api/v1/orders',401)
 request(host,'/api/v1/locations/countries',200)
 _,redirect=request(host,'/bff/auth/login',302)
 assert redirect.hostname=='login.fe3dr.com'
 params=parse_qs(redirect.query)
 assert params['redirect_uri']==['https://'+host+'/bff/auth/callback']
 assert params['identity_provider']==['Google'] and params['code_challenge_method']==['S256']
 assert params['state'] and params['nonce']
 clients.add(params['client_id'][0])
 _,google=request(redirect.hostname,redirect.path+'?'+redirect.query,302)
 assert google.hostname=='accounts.google.com',google.hostname
 assert parse_qs(google.query)['redirect_uri']==['https://login.fe3dr.com/oauth2/idpresponse']
 print(host,'OK',len(assets),'assets, API, session, CSRF and Google')
assert len(clients)==3
assert request('www.fe3dr.com','/',302)[1].hostname=='fe3dr.com'
