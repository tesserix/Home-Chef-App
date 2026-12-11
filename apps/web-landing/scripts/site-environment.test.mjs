import assert from 'node:assert/strict';
import { test } from 'node:test';

test('development site and vendor links use the configured Fe3dr origins', async (t) => {
  const saved = {
    NEXT_PUBLIC_SITE_URL: process.env.NEXT_PUBLIC_SITE_URL,
    NEXT_PUBLIC_VENDOR_PORTAL_URL: process.env.NEXT_PUBLIC_VENDOR_PORTAL_URL,
  };
  t.after(() => {
    for (const [name, value] of Object.entries(saved)) {
      if (value === undefined) delete process.env[name];
      else process.env[name] = value;
    }
  });
  process.env.NEXT_PUBLIC_SITE_URL = 'https://dev.fe3dr.com';
  process.env.NEXT_PUBLIC_VENDOR_PORTAL_URL = 'https://vendors.dev.fe3dr.com';
  const site = await import('../lib/site.ts?development-test');
  assert.equal(site.SITE_URL, 'https://dev.fe3dr.com');
  assert.equal(site.VENDOR_PORTAL_URL, 'https://vendors.dev.fe3dr.com');
});
