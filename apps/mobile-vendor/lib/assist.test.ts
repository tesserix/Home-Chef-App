import { test, expect } from '@jest/globals';
import { choices, uniqueTags } from '../../../packages/chef-assist/onboarding';
test('sends only controlled choices and no form fields', () => {
  const user = {
    vertical: 'mixed' as const,
    cuisines: ['Indian'],
    email: 'private',
    description: 'private',
    bank: 'private',
    option: 'private',
  };
  expect(choices(user)).toEqual({ vertical: 'mixed', cuisines: ['Indian'] });
  expect(
    choices({ vertical: 'staff', option: 'support', cuisines: ['private'] }),
  ).toEqual({ vertical: 'staff', option: 'support' });
});
test('deduplicates and restricts suggestions to available choices', () => {
  expect(
    uniqueTags(
      ['Chinese', 'Italian', 'italian', 'invalid'],
      ['Chinese'],
      ['Chinese', 'Italian'],
    ),
  ).toEqual(['Italian']);
});
