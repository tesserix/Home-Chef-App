const {test}=require('node:test');
const assert=require('node:assert/strict');
const {withPreviewRuntime}=require('./expo-preview-runtime.cjs');
const sha='a'.repeat(40);
const config={name:'HomeChef',runtimeVersion:{policy:'fingerprint'},extra:{region:'AU'}};

test('uses the same preview runtime on GitHub and EAS builders',()=>{
 const local=withPreviewRuntime(config,{HOMECHEF_PREVIEW_BUILD:'1',GITHUB_SHA:sha});
 const cloud=withPreviewRuntime(config,{HOMECHEF_PREVIEW_BUILD:'1',EAS_BUILD_GIT_COMMIT_HASH:sha});
 assert.deepEqual(local,cloud);assert.equal(local.runtimeVersion,'preview-'+sha);
 assert.deepEqual(config.runtimeVersion,{policy:'fingerprint'});assert.equal(local.extra,config.extra);
});
test('preserves ordinary runtime policy outside preview builds',()=>{
 assert.equal(withPreviewRuntime(config,{}),config);
 assert.equal(withPreviewRuntime(config,{HOMECHEF_PREVIEW_BUILD:'0',GITHUB_SHA:sha}),config);
});
test('rejects missing, malformed and inconsistent preview commit identities',()=>{
 for(const value of ['',undefined,'abc','../invalid','x'.repeat(40)])assert.throws(()=>withPreviewRuntime(config,{HOMECHEF_PREVIEW_BUILD:'1',GITHUB_SHA:value}));
 assert.throws(()=>withPreviewRuntime(config,{HOMECHEF_PREVIEW_BUILD:'1',GITHUB_SHA:sha,EAS_BUILD_GIT_COMMIT_HASH:'b'.repeat(40)}));
});
