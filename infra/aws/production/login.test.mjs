import { readFileSync } from 'node:fs';
import vm from 'node:vm';
import assert from 'node:assert/strict';
import test from 'node:test';
const template = readFileSync(new URL('./login.js.tftpl',import.meta.url),'utf8');
const clients = {'admin-login.fe3dr.com': 'adm','vendor-login.fe3dr.com':'ven'};
const handler=vm.runInNewContext(template.replace('${clients}',JSON.stringify(clients))+';handler');
for(const [host,id] of Object.entries(clients)){
 test(host+' preserves PKCE, state and callback, rejects other clients',()=>{
  const params={client_id:id,redirect_uri:'homechef-'+host.split('-')[0]+':/auth/callback',response_type:'code',scope:'openid email profile',identity_provider:'Google',state:'a+b',code_challenge:'abc',code_challenge_method:'S256'};
  const req={method:'GET',uri:'/oauth2/authorize',headers:{host:{value:host}},querystring:Object.fromEntries(Object.entries(params).map(([k,v])=>[k,{value:encodeURIComponent(v)}]))};
  const response=handler({request:req});
  assert.equal(response.statusCode,302);
  const target=new URL(response.headers.location.value);
  assert.equal(target.origin+target.pathname,'https://login.fe3dr.com/oauth2/authorize');
  assert.deepEqual(Object.fromEntries(target.searchParams),params);
  for(const change of [{method:'POST'},{uri:'/oauth2/token'},{querystring:{...req.querystring,client_id:{value:'wrong'}}},{querystring:{...req.querystring,state:{value:'a',multiValue:[{},{}]}}}])assert.equal(handler({request:{...req,...change}}).statusCode,400);
 });
}
