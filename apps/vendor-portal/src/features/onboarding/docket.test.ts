import { expect, it } from 'vitest';
import { currentTask, parseDish, emptyDish, hoursFor } from '../../../../../packages/chef-assist/docket';

it('preserves portion, weekday zero and local calendar dates', () => {
  const fields = { ...emptyDish(), name: 'Idli', size: '2 pieces', price: '7.50', days: [0], dates: '2028-02-29' };
  expect(parseDish(fields)).toMatchObject({ price: 7.5, days: [0], dates: ['2028-02-29'] });
  expect(() => parseDish({ ...fields, dates: '2027-02-29' })).toThrow();
  expect(() => parseDish({ ...fields, price: '1.123' })).toThrow();
});

it('follows the actual checkpoint, including final review', () => {
  expect([0, 1, 2].map(step => currentTask(['Dal'], step))).toEqual(['Kitchen story', 'Dal', 'Review']);
});

it('maps local opening hours without interpreting them in UTC', () => {
  expect(hoursFor({ open: '09:00', close: '17:30', weekdays: [0, 3] })).toEqual({
    sunday: { open: '09:00', close: '17:30' }, wednesday: { open: '09:00', close: '17:30' },
  });
  expect(() => hoursFor({ open: '18:00', close: '09:00', weekdays: [1] })).toThrow();
});
