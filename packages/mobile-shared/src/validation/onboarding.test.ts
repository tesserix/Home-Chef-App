import { expect, it } from 'vitest';
import { deviceMarket, detectedAddress, nationalPhone } from './onboarding';
it('uses the local time zone even with a foreign language setting', () => {
  expect(deviceMarket('Australia/Melbourne', 'en-IN')).toBe('AU');
  expect(deviceMarket('Pacific/Auckland', 'en-US')).toBe('NZ');
  expect(deviceMarket('UTC', 'en-AU')).toBe('AU');
  expect(deviceMarket('Asia/Kolkata', 'en-AU')).toBe('IN');
});
it('keeps only supported address countries and the street number', () => {
  expect(
    detectedAddress({
      isoCountryCode: 'AU',
      streetNumber: '12',
      street: 'High St',
      district: 'Richmond',
      city: 'Melbourne',
      postalCode: '3121',
    }),
  ).toMatchObject({ country: 'AU', street: '12 High St', city: 'Richmond', postcode: '3121' });
  expect(detectedAddress({ isoCountryCode: 'US' })).toBeNull();
});
it('allows local and international mobile formats', () => {
  expect(nationalPhone('0412 345 678', 'AU')).toBe('412345678');
  expect(nationalPhone('+61 412345678', 'AU')).toBe('412345678');
  expect(nationalPhone('021 123 4567', 'NZ')).toBe('211234567');
});
import { vi } from 'vitest';
import { locateAddress } from './onboarding';
it('only asks for location on an explicit request and skips GPS on denial', async () => {
  const location = {
    requestForegroundPermissionsAsync: vi.fn(async () => ({ granted: true })),
    getForegroundPermissionsAsync: vi.fn(async () => ({ granted: false })),
    getCurrentPositionAsync: vi.fn(async () => ({ coords: { latitude: -37, longitude: 145 } })),
    reverseGeocodeAsync: vi.fn(async () => [{ isoCountryCode: 'AU', street: 'High St' }]),
  };
  expect(await locateAddress(location)).toBeNull();
  expect(location.requestForegroundPermissionsAsync).not.toHaveBeenCalled();
  expect(location.getCurrentPositionAsync).not.toHaveBeenCalled();
  expect(await locateAddress(location, true)).toMatchObject({
    country: 'AU',
    street: 'High St',
    latitude: -37,
  });
});
