import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import { runInNewContext } from 'node:vm';

test('docs status uses the actual BFF session response contract', async () => {
  const status = { textContent: 'Google access verified' };
  const swagger = () => {};
  swagger.presets = { apis: {} };
  const source = await readFile(new URL('../docs/development.js', import.meta.url), 'utf8');
  runInNewContext(source, {
    SwaggerUIBundle: swagger, SwaggerUIStandalonePreset: {}, URL,
    document: { getElementById: id => { assert.equal(id, 'session-status'); return status; } },
    fetch: async (path, options) => {
      assert.equal(path, '/bff/auth/session');
      assert.equal(options.credentials, 'include');
      return { ok: true, json: async () => ({ user_id: 'test-user', email: 'allowed@example.com', role: 'admin', pool: 'internal', expires_at: 123 }) };
    },
  });
  await new Promise(resolve => setImmediate(resolve));
  assert.equal(status.textContent, 'API session: allowed@example.com');
});
