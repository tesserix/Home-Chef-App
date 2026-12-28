import test from 'node:test';
import assert from 'node:assert/strict';
import { retryable } from './capacity.mjs';

test('retry only a hosted capacity failure for the pinned vendor build', () => {
  const run = {id:52200169289, name:'Fe3dr Mobile - GitHub Build', head_branch:'main',
    head_sha:'0143bf9ae73e59d32dafa577badb40623c42c20b',event:'workflow_dispatch',
    run_attempt:1,status:'completed',conclusion:'failure'};
  const job = {name:'Build mobile-vendor (ios)',labels:['xcode-27'],runner_name:'',steps:[]};
  const notes = [{message:'The job was not acquired by Runner of type hosted even after multiple attempts'}];
  assert.ok(retryable(run,[job],notes));
  for (const change of [{id:0},{head_sha:'other'},{status:'queued'},{conclusion:'cancelled'},{run_attempt:12}])
    assert.ok(!retryable({...run,...change},[job],notes));
  for (const change of [{steps:[{}]},{runner_name:'Mac'},{labels:['macos-26']},{name:'other'}])
    assert.ok(!retryable(run,[{...job,...change}],notes));
  assert.ok(!retryable(run,[job,job],notes));
  assert.ok(!retryable(run,[job],[]));
});
