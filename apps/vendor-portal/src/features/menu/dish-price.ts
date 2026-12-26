import { z } from 'zod';

export function dishPrice(country?: string) {
  const dollars = country === 'AU' || country === 'NZ';
  return z
    .number({ error: 'Price is required' })
    .min(dollars ? 0.01 : 20, dollars ? 'Enter at least $0.01' : 'Minimum price is ₹20')
    .max(9999.99, 'Price must be under 10,000');
}
