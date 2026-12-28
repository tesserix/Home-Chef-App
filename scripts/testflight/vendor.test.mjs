import test from 'node:test';
import assert from 'node:assert/strict';
import { selectGroups, selectBuild } from './vendor.mjs';

test('only a unique processed Vendor build is eligible', () => {
  const build = {id:'id',attributes:{version:'67',processingState:'VALID',expired:false}};
  assert.equal(selectBuild([build],'67'),build);
  for (const builds of [[],[build,build],[{...build,attributes:{...build.attributes,expired:true}}]]) {
    assert.throws(() => selectBuild(builds,'67'));
  }
  assert.throws(() => selectBuild([build],'66'));
});

test('only named groups regardless of existing link state', () => {
  const internal = {id:'1',attributes:{isInternalGroup:true,name:'Internal Testing'}};
  const external = {id:'2',attributes:{isInternalGroup:false,name:'Fe3dr Vendor Beta',publicLinkEnabled:false}};
  assert.deepEqual(selectGroups([external,internal]),[internal,external]);
  assert.deepEqual(selectGroups([external,internal,{id:"3",attributes:{isInternalGroup:true,name:"Sales"}}]),[internal,external]);
  assert.throws(() => selectGroups([internal,internal,external]));
  const linked = {...external,attributes:{...external.attributes,publicLinkEnabled:true}};
  assert.deepEqual(selectGroups([internal,linked]),[internal,linked]);
  assert.throws(() => selectGroups([internal,external,linked]));
  assert.throws(() => selectGroups([internal]));
});

test('membership is verified using the beta group build relationship', async () => {
  const { missingGroups } = await import('./vendor.mjs');
  const groups = [{id:'internal'},{id:'beta'}];
  const missing = await missingGroups(groups, 'b', async path => {
    if (path === 'betaGroups/internal/relationships/builds?limit=200') return [{id:'b'}];
    assert.equal(path, 'betaGroups/beta/relationships/builds?limit=200');
    return [{id:'old'}];
  });
  assert.deepEqual(missing,[groups[1]]);
});

test('customer distribution needs one internal and one external group for that app', () => {
  const internal = {id:'1',attributes:{isInternalGroup:true,name:'Internal Testing'}};
  const external = {id:'2',attributes:{isInternalGroup:false,name:'Fe3dr Beta'}};
  const sales = {id:'3',attributes:{isInternalGroup:true,name:'Sales'}};
  assert.throws(() => selectGroups([sales,external], 'customer'));
  assert.deepEqual(selectGroups([sales,external,internal], 'customer'),[internal,external]);
  assert.throws(() => selectGroups([internal], 'customer'));
  assert.throws(() => selectGroups([internal,external,external], 'customer'));
  assert.throws(() => selectGroups([internal,external], 'unknown'));
});
