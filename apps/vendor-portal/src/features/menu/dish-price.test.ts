import { expect, it } from 'vitest';
import { dishPrice } from './dish-price';

it('accepts a $3 base portion in Australia and New Zealand while preserving the Indian minimum', () => {
  for (const market of ['AU', 'NZ']) {
    expect(dishPrice(market).safeParse(3).success).toBe(true);
    expect(dishPrice(market).safeParse(0).success).toBe(false);
  }
  expect(dishPrice('IN').safeParse(19).success).toBe(false);
  expect(dishPrice('IN').safeParse(20).success).toBe(true);
});
