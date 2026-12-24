import test from "node:test";
import assert from "node:assert/strict";
import {readFileSync} from "node:fs";
import {runInNewContext} from "node:vm";

const handler=runInNewContext(readFileSync(new URL("viewer.js",import.meta.url),"utf8")+"; handler");
const request=(host,uri)=>handler({request:{headers:{host:{value:host}},uri}});
test("each portal has a separate cache key and SPA fallback",()=>{
  for(const host of ["fe3dr.com","delivery.fe3dr.com","vendors.fe3dr.com"]){
    assert.equal(request(host,"/login").uri,"/"+host+"/index.html");
    assert.equal(request(host,"/assets/module.js").uri,"/"+host+"/assets/module.js");
    assert.equal(request(host,"/assets/missing").uri,"/"+host+"/assets/missing");
    assert.equal(request(host,"/other.portal/index.html").uri,"/"+host+"/other.portal/index.html");
  }
});
test("unknown hosts, internal paths and traversal never resolve to a portal",()=>{
  assert.equal(request("untrusted.invalid","/").statusCode,404);
  for (const uri of ["/internal/users/upsert","/../private","/.env","/%2e%2e/private","/bff","/auth","/api"])
    assert.equal(request("fe3dr.com",uri).statusCode,404);
});

test("reviewers receive public documents directly on clean URLs", () => {
  for (const slug of ["privacy", "support", "account-deletion", "terms"]) {
    for (const suffix of ["", "/"]) {
      assert.equal(request("fe3dr.com", "/" + slug + suffix).uri, "/fe3dr.com/" + slug + ".html");
    }
    assert.equal(request("vendors.fe3dr.com", "/" + slug).uri, "/vendors.fe3dr.com/index.html");
  }
  assert.equal(request("fe3dr.com", "/privacy/extra").uri, "/fe3dr.com/index.html");
});
