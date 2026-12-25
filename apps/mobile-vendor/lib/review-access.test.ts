import { expect, it } from '@jest/globals';
import { canOpenReviewPath } from './review-access';

it('keeps review actions available only to the original applicant', () => {
  for (const path of ['/documents/renew', '/application-profile']) {
    expect(canOpenReviewPath(path, true)).toBe(true);
    expect(canOpenReviewPath(path, false)).toBe(false);
  }
  expect(canOpenReviewPath('/', false)).toBe(true);
  for (const path of ['/orders', '/profile', '/documents', '/menu', '/payout', '/review']) {
    expect(canOpenReviewPath(path, true)).toBe(false);
  }
});
