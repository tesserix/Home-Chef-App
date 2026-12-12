const {test}=require('node:test');
const assert=require('node:assert/strict');
const {assertFinishedBuild}=require('./eas-build-results.cjs');
const finished={id:'017cdd36-f481-493c-b52d-f778a14f3efc',status:'FINISHED',platform:'IOS',gitCommitHash:'a'.repeat(40),artifacts:{buildUrl:'https://example.com/preview.tar.gz'}};

test('accepts a finished build with an artifact and matching source',()=>{
 assert.doesNotThrow(()=>assertFinishedBuild(finished,'ios','a'.repeat(40)));
});
test('rejects cancelled builds even when the CLI exits successfully',()=>{
 assert.throws(()=>assertFinishedBuild({...finished,status:'CANCELED'},'ios','a'.repeat(40)),/FINISHED/);
});
test('rejects a finished build without a downloadable artifact',()=>{
 assert.throws(()=>assertFinishedBuild({...finished,artifacts:{}},'ios','a'.repeat(40)),/artifact/);
});
test('rejects an artifact for another platform',()=>{
 assert.throws(()=>assertFinishedBuild(finished,'android','a'.repeat(40)),/platform/);
});
test('rejects a build from a different source commit',()=>{
 assert.throws(()=>assertFinishedBuild(finished,'ios','b'.repeat(40)),/source/);
});
