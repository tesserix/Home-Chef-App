import { describe, it, expect, jest } from '@jest/globals';

// The functions under test are pure mappers; mock lib/api so importing the
// module doesn't pull axios + the auth store at test time.
jest.mock('../lib/api', () => ({ api: { get: jest.fn() } }));

import { mapChef, mapMenuItem } from './useChefs';

describe('mapChef', () => {
  it.each(['AUD', 'NZD'])('preserves kitchen currency %s', (currency) => {
    expect(mapChef({ id: 'market-chef', currency })).toMatchObject({ currency });
  });
  it('translates the API shape to the customer UI shape', () => {
    const chef = mapChef({
      id: 'c1',
      businessName: 'Anita Kitchen',
      cuisines: ['North Indian', 'Chinese'],
      rating: 4.5,
      totalReviews: 12,
      isOnline: true,
      acceptingOrders: true,
      bannerImage: 'banner.jpg',
      prepTime: '30 min',
      minimumOrder: 150,
      deliveryFee: 29,
      latitude: 18.5,
      longitude: 73.8,
    });

    expect(chef).toMatchObject({
      id: 'c1',
      name: 'Anita Kitchen',
      cuisine: 'North Indian · Chinese',
      rating: 4.5,
      reviewCount: 12,
      isOpen: true,
      imageUrl: 'banner.jpg',
      deliveryTime: '30 min',
      minimumOrder: 150,
      deliveryFee: 29,
      latitude: 18.5,
      longitude: 73.8,
    });
  });

  it('is open only when online AND accepting orders (no server availability)', () => {
    expect(mapChef({ id: 'c', isOnline: true, acceptingOrders: false }).isOpen).toBe(false);
    expect(mapChef({ id: 'c', isOnline: false, acceptingOrders: true }).isOpen).toBe(false);
    expect(mapChef({ id: 'c', isOnline: true, acceptingOrders: true }).isOpen).toBe(true);
  });

  it('server availability overrides the flags — past-cutoff chef reads closed', () => {
    // The prod bug: accepting_orders is true, but the daily cutoff has passed. The
    // server-computed availability is authoritative, so the card must read closed.
    const chef = mapChef({
      id: 'c',
      isOnline: true,
      acceptingOrders: true,
      availability: { orderable: false, status: 'closed', label: 'Closed' },
    });
    expect(chef.isOpen).toBe(false);
    expect(chef.availability?.status).toBe('closed');
  });

  it('server availability drives isOpen when orderable', () => {
    const chef = mapChef({
      id: 'c',
      isOnline: false,
      acceptingOrders: false,
      availability: { orderable: true, status: 'closing_soon', label: 'Closing soon · 20 min', minutesToChange: 20 },
    });
    expect(chef.isOpen).toBe(true);
    expect(chef.availability?.minutesToChange).toBe(20);
  });

  it('carries the server unavailable message through (#794)', () => {
    // The reduced payload for a kitchen under maintenance explains itself; the
    // mapper must not drop that copy, or the screen is back to a bare "Closed".
    const msg = 'Sorry for the inconvenience. This kitchen is temporarily unavailable due to maintenance and will reopen soon.';
    expect(mapChef({ id: 'c', unavailableMessage: msg }).unavailableMessage).toBe(msg);
    expect(mapChef({ id: 'c' }).unavailableMessage).toBeUndefined();
  });

  it('badges a test kitchen from the API testMode flag (#1163)', () => {
    // The API only sets testMode for an allowlisted tester; every other viewer
    // gets the closed payload with the flag stripped, so the badge is safe.
    expect(mapChef({ id: 'c', testMode: true }).mode).toBe('test');
    expect(mapChef({ id: 'c' }).mode).toBe('live');
  });

  it('prefers banner > kitchen photo > avatar for the card image', () => {
    expect(
      mapChef({ id: 'c', bannerImage: 'b.jpg', kitchenPhotos: ['k.jpg'], profileImage: 'p.jpg' }).imageUrl,
    ).toBe('b.jpg');
    expect(
      mapChef({ id: 'c', kitchenPhotos: ['k.jpg'], profileImage: 'p.jpg' }).imageUrl,
    ).toBe('k.jpg');
    expect(mapChef({ id: 'c', profileImage: 'p.jpg' }).imageUrl).toBe('p.jpg');
    expect(mapChef({ id: 'c' }).imageUrl).toBeUndefined();
  });

  it('applies safe defaults for missing fields', () => {
    const chef = mapChef({ id: 'c' });
    expect(chef.name).toBe('');
    expect(chef.cuisine).toBe('');
    expect(chef.rating).toBe(0);
    expect(chef.reviewCount).toBe(0);
    expect(chef.isOpen).toBe(false);
  });
});

describe('mapMenuItem', () => {
  const categories = new Map([['cat-1', 'Starters']]);

  it('keeps the vendor base separate from the all-in customer price', () => {
    const item = mapMenuItem({ id: 'm', chefId: 'c', name: 'Thali', price: 12.50, customerPrice: 13.75 }, categories);
    expect(item.price).toBe(12.50);
    expect(item.customerPrice).toBe(13.75);
  });

  it('maps fields and resolves category name', () => {
    const mi = mapMenuItem(
      { id: 'm1', chefId: 'c1', categoryId: 'cat-1', name: 'Samosa', price: 40 },
      categories,
    );
    expect(mi).toMatchObject({
      id: 'm1',
      chefId: 'c1',
      name: 'Samosa',
      price: 40,
      category: 'Starters',
      isAvailable: true, // defaults true when omitted
    });
  });

  it('prefers imageUrl, then images[0].url', () => {
    expect(
      mapMenuItem({ id: 'm', chefId: 'c', name: 'x', price: 1, imageUrl: 'a.jpg', images: [{ url: 'b.jpg' }] }, categories).imageUrl,
    ).toBe('a.jpg');
    expect(
      mapMenuItem({ id: 'm', chefId: 'c', name: 'x', price: 1, images: [{ url: 'b.jpg' }] }, categories).imageUrl,
    ).toBe('b.jpg');
  });

  it('honors an explicit isAvailable:false', () => {
    expect(
      mapMenuItem({ id: 'm', chefId: 'c', name: 'x', price: 1, isAvailable: false }, categories).isAvailable,
    ).toBe(false);
  });
});
