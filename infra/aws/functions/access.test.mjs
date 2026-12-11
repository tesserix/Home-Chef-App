import { test } from 'node:test';
import assert from 'node:assert/strict';
import { handler } from './access.mjs';
process.env.APPLICATION_CLIENT_ID = 'application-client';
process.env.DOCS_CLIENT_ID = 'docs-client';
const event = (email, overrides = {}) => ({ callerContext: { clientId: 'docs-client' }, triggerSource: 'PreSignUp_ExternalProvider', userName: 'Google_123', request: { userAttributes: { email, email_verified: 'true', identities: JSON.stringify([{ providerName: 'Google' }]), ...overrides } }, response: {} });
for (const email of ['samyak.rout@gmail.com', 'mahesh.sangawar@gmail.com']) {
  test(`allows verified Google identity ${email}`, async () => {
    const result = await handler(event(email));
    assert.equal(result.response.autoConfirmUser, true);
  });
}
for (const [name, input] of [
  ['unlisted address', event('other@gmail.com')],
  ['suffix spoof', event('samyak.rout@gmail.com.evil.example')],
  ['unverified identity', event('samyak.rout@gmail.com', { email_verified: 'false' })],
  ['missing email', event(undefined)],
  ['malformed request', {}],
  ['local password signup', { ...event('samyak.rout@gmail.com'), triggerSource: 'PreSignUp_SignUp', userName: 'local-user' }],
  ['refresh from different provider', { ...event('samyak.rout@gmail.com', { identities: JSON.stringify([{ providerName: 'SignInWithApple' }]) }), triggerSource: 'TokenGeneration_RefreshTokens' }],
]) test(`denies ${name}`, async () => assert.rejects(() => handler(input), /not authorized/));
test('rechecks the allowlist when refreshing tokens', async () => {
  const input = event('other@gmail.com'); input.triggerSource = 'TokenGeneration_RefreshTokens';
  await assert.rejects(() => handler(input), /not authorized/);
});
test('does not mark tokens as verified itself', async () => {
  const input = event('samyak.rout@gmail.com'); input.triggerSource = 'TokenGeneration_HostedAuth';
  const result = await handler(input);
  assert.deepEqual(result.response, {});
});

for (const triggerSource of ['PreSignUp_ExternalProvider', 'TokenGeneration_HostedAuth', 'TokenGeneration_RefreshTokens']) {
  test(`ordinary application allows any verified Google email for ${triggerSource}`, async () => {
    const input = event('ordinary-user@example.com');
    input.callerContext.clientId = 'application-client';
    input.triggerSource = triggerSource;
    const result = await handler(input);
    assert.equal(result.request.userAttributes.email, 'ordinary-user@example.com');
  });
}
for (const [name, clientId] of [['missing client', undefined], ['unknown client', 'unknown-client']]) {
  test(`denies ${name} even for an allowlisted email`, async () => {
    const input = event('samyak.rout@gmail.com');
    input.callerContext.clientId = clientId;
    await assert.rejects(() => handler(input), /not authorized/);
  });
}
for (const overrides of [{ email_verified: 'false' }, { identities: '[{"providerName":"Apple"}]' }]) {
  test(`application still requires verified Google identity ${JSON.stringify(overrides)}`, async () => {
    const input = event('ordinary-user@example.com', overrides);
    input.callerContext.clientId = 'application-client';
    input.triggerSource = 'TokenGeneration_HostedAuth';
    await assert.rejects(() => handler(input), /not authorized/);
  });
}
test('missing configured client IDs fail closed', async () => {
  const previous = process.env.APPLICATION_CLIENT_ID;
  delete process.env.APPLICATION_CLIENT_ID;
  try {
    const input = event('samyak.rout@gmail.com');
    input.callerContext.clientId = 'application-client';
    await assert.rejects(() => handler(input), /not authorized/);
  } finally { process.env.APPLICATION_CLIENT_ID = previous; }
});

test('existing public app user cannot obtain a documentation login token', async () => {
  const input = event('ordinary-user@example.com');
  input.triggerSource = 'TokenGeneration_HostedAuth';
  await assert.rejects(() => handler(input), /not authorized/);
});
