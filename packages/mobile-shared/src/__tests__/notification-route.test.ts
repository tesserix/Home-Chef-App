import { expect, it } from 'vitest';
import { notificationRoute } from '../hooks/notification-route';

it('routes event payloads to the correct app and accepts both API key styles', () => {
  expect(notificationRoute('customer', { order_id: 'o1', type: 'delivery_assigned' })).toBe('/order/o1');
  expect(notificationRoute('vendor', { orderId: 'o1' })).toBe('/orders/o1');
  expect(notificationRoute('customer', { meal_plan_id: 'p' })).toBe('/meal-plans/p');
  expect(notificationRoute('vendor', { type: 'review_posted' })).toBe('/reviews');
  expect(notificationRoute('customer', { type: 'daily_menu_published', chefId: 'a' })).toBe('/chef/a');
  expect(notificationRoute('customer', { type: 'loyalty_earned' })).toBe('/loyalty');
  expect(notificationRoute('vendor', { type: 'weekly_statement' })).toBe('/earnings');
  expect(notificationRoute('customer', { orderId: '../secret' })).toBeNull();
  expect(notificationRoute('vendor', { deeplink: 'https://example.com' })).toBeNull();
});

it('opens actionable screens instead of a generic detail page', () => {
  expect(notificationRoute('customer', { type: 'refund_choice', meal_plan_id: 'p' })).toBe('/meal-plans/refund-choices');
  expect(notificationRoute('vendor', { type: 'chef_action_required' })).toBe('/settings');
  expect(notificationRoute('vendor', { type: 'document_reviewed' })).toBe('/documents/renew');
  expect(notificationRoute('vendor', { type: 'review_posted', order_id: 'o1' })).toBe('/reviews');
  expect(notificationRoute('customer', { group_order_id: 'g1' })).toBe('/group-order/g1');
});
