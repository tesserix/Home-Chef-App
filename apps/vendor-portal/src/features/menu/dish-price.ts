import { z } from 'zod';

export function dishPrice(_country?: string) {
  return z
    .number({ error: 'Price is required' })
    .min(20, 'Minimum price is ₹20')
    .max(9999.99, 'Price must be under ₹10,000');
}
