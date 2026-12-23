import { test } from 'node:test';
import assert from 'node:assert/strict';
import { deployment } from './config.mjs';

test('only explicit matching stages can read Terraform resources', () => {
  assert.throws(() => deployment('prod'));
  assert.throws(() => deployment('production', '737498657979'));
  assert.throws(() => deployment('development', '838547582458'));
  assert.equal(deployment('production', '838547582458').repo, 'fe3dr-production');
  assert.equal(deployment('development', '737498657979').repo, 'homechef-development');
});

test('production references only the Fe3dr ECS service and Cognito pool', () => {
  const { service, pool } = deployment('production', '838547582458');
  assert.equal(service, 'fe3dr-production');
  assert.equal(pool, 'fe3dr-production-users');
});

test('portals can only deploy a pinned image to production and match three web hosts', async () => {
  const {webRelease} = await import('./config.mjs');
  const digest='sha256:'+'a'.repeat(64);
  assert.throws(()=>webRelease('development',digest));
  assert.throws(()=>webRelease('production','latest'));
  assert.deepEqual(webRelease('production',digest).hosts,['fe3dr.com','vendors.fe3dr.com','delivery.fe3dr.com']);
});

test("production keeps only a dormant web fallback after CloudFront cutover", async () => {
  const {webRelease} = await import("./config.mjs");
  assert.equal(webRelease("production","sha256:"+"a".repeat(64)).standbyCount, 0);
});
