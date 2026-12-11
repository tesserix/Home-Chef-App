import { test } from 'node:test';
import assert from 'node:assert/strict';
import { handler } from './access.mjs';
const event = (email, overrides = {}) => ({ triggerSource: 'PreSignUp_ExternalProvider', userName: 'Google_123', request: { userAttributes: { email, email_verified: 'true', identities: JSON.stringify([{ providerName: 'Google' }]), ...overrides } }, response: {} });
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
