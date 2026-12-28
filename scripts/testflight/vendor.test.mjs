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
