import { expect, it } from '@jest/globals';
import { menuCalendar, menuSaved } from './daily-menu';

it('starts today even before 11am in Melbourne and crosses New Year', () => {
  const dates = menuCalendar(new Date('2026-12-26T21:30:00Z'), 'Australia/Melbourne');
  expect(dates[0]).toBe('2026-12-27');
  expect(dates[13]).toBe('2027-01-09');
  expect(menuCalendar(new Date('2026-10-03T16:01:00Z'), 'Australia/Melbourne')[0]).toBe('2026-10-04');
});

it('does not announce success if the server loses a saved dish', () => {
  const item = { name: 'Thali', slot: 'lunch', variant: 'veg', price: 12.5 };
  const day = { date: '2026-12-27', isPublished: false, items: [item] };
  expect(menuSaved(day, [])).toBe(false);
  expect(menuSaved(day, [{ ...day, items: [] }])).toBe(false);
  expect(menuSaved(day, [{ ...day, isPublished: true }])).toBe(false);
  expect(menuSaved(day, [day])).toBe(true);
});
