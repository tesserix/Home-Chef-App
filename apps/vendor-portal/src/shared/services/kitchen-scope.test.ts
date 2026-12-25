import { expect, test } from 'vitest';
import { kitchenPath, canOpen } from './kitchen-scope';

test('only scopes kitchen operations and preserves search parameters', () => {
  expect(kitchenPath('/chef/orders?page=2', 'olive')).toBe('/chef/orders?page=2&kitchenId=olive');
  expect(kitchenPath('/chef/team', 'olive')).toBe('/chef/team');
  expect(kitchenPath('/chef/menu', '')).toBe('/chef/menu');
  expect(kitchenPath('/auth/me', 'olive')).toBe('/auth/me');
});

test('chef navigation stays within operations', () => {
  expect(canOpen('chef', '/orders/12')).toBe(true);
  expect(canOpen('chef', '/menu')).toBe(true);
  expect(canOpen('chef', '/payout')).toBe(false);
  expect(canOpen('chef', '/orders-finance')).toBe(false);
  expect(canOpen('owner', '/payout')).toBe(true);
});
