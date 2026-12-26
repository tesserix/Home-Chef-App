import { beforeEach, expect, it } from 'vitest';
import { useCartStore } from './cart-store';
import type { MenuItem } from '@/shared/types';

const dish = { id: 'dal', chefId: 'kitchen', name: 'Dal', price: 3 } as MenuItem;
const monday = { ...dish, serviceDate: '2026-12-28' };

beforeEach(() => useCartStore.getState().clearCart());

it('preserves the menu date when increasing quantity', () => {
  const { addItem } = useCartStore.getState();
  addItem(monday, 1);
  addItem(monday, 2);
  expect(useCartStore.getState().items).toMatchObject([{ serviceDate: monday.serviceDate, quantity: 3 }]);
});

it('keeps the existing day intact when another day or an undated dish is added', () => {
  const { addItem } = useCartStore.getState();
  addItem(monday, 1);
  const tuesday = { ...dish, serviceDate: '2026-12-29' };
  expect(() => addItem(tuesday, 1)).toThrow('DIFFERENT_DATE');
  expect(() => addItem(dish, 1)).toThrow('DIFFERENT_DATE');
  expect(useCartStore.getState().getItemCount()).toBe(1);
});

it.each(['AUD', 'NZD', 'INR'])('keeps the source currency %s with a dated cart', (currency) => {
  const cart = useCartStore.getState();
  cart.setChef({ id: dish.chefId, businessName: 'Kitchen', currency, minimumOrder: 0, deliveryFee: 0 });
  cart.addItem(monday, 2);
  expect(useCartStore.getState().chef?.currency).toBe(currency);
  expect(useCartStore.getState().getSubtotal()).toBe(6);
});
