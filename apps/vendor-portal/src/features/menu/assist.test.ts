import { expect, it } from 'vitest';
import { comparison, validReview, fillBlanks } from '../../../../../packages/chef-assist/menu';
it('keeps chef edits and fills only empty fields', () => {
  expect(fillBlanks('My curry', '', { name: 'Curry', description: 'A golden curry' })).toEqual({
    description: 'A golden curry',
  });
});
it('shows advisory evidence and never invents a market price', () => {
  expect(comparison({ grams: 250, low: 250, high: 250 })).toContain('₹250');
  expect(comparison({ grams: 250 })).not.toContain('₹');
});
it('requires both a meaningful explanation and consent', () => {
  expect(validReview('Family pack for four', false)).toBe(false);
  expect(validReview('.....................', true)).toBe(false);
  expect(validReview('Family pack for four', true)).toBe(true);
});
