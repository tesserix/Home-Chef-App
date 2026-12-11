import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen, waitFor, cleanup } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter } from 'react-router';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { apiClient } from '@/shared/services/api-client';
import CheckoutPage from './CheckoutPage';

const fixture = vi.hoisted(() => ({ country: 'AU', currency: 'AUD', postcode: '3000' }));
vi.mock('@/app/store/cart-store', () => ({ useCartStore: () => ({
  chefId: 'chef-1', chef: { businessName: 'Test Kitchen', currency: fixture.currency },
  items: [{ id: 'item-1', menuItemId: 'menu-1', name: 'Lunch', quantity: 1, price: 25 }],
  getSubtotal: () => 25,
}) }));
vi.mock('@/shared/utils/format-price', () => ({ useFormatPrice: () => (n: number) => String(n) }));
vi.mock('../hooks/useDeliveryQuote', () => ({ useDeliveryQuote: () => ({ data: undefined }) }));
vi.mock('../components/CheckoutCredits', () => ({ CheckoutCredits: () => null }));
vi.mock('../components/StripeCheckout', () => ({ StripeCheckout: () => null }));
vi.mock('../components/AddressSearch', () => ({ AddressSearch: ({ onPick }: { onPick: (s: unknown) => void }) => (
  <button type="button" onClick={() => onPick({
    description: '10 Test Street', line1: '10 Test Street', city: 'Test City',
    region: 'Test State', postal: fixture.postcode, country: fixture.country,
    lat: -37.8, lon: 144.9,
  })}>Pick address</button>
) }));

afterEach(cleanup);
beforeEach(() => {
  vi.restoreAllMocks();
  vi.spyOn(apiClient, 'get').mockImplementation(async (path) => {
    if (path === '/addresses') return [];
    if (path.includes('delivery-slots')) return { slotsEnabled: false, slots: [] };
    if (path.includes('fulfillment-times')) return { times: [] };
    return {};
  });
  vi.spyOn(apiClient, 'post').mockImplementation(async (path, body) =>
    path === '/addresses' ? { id: 'address-1', ...body as object } : { warnings: [] });
});

function renderCheckout() {
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
    <MemoryRouter><CheckoutPage /></MemoryRouter>
  </QueryClientProvider>);
}

describe('checkout address country', () => {
  it.each([
    ['AU', 'AUD', '3000'], ['NZ', 'NZD', '1010'], ['IN', 'INR', '560001'],
    ['NZ', 'NZD', '0110'],
  ])('saves %s addresses with their postcode and country', async (country, currency, postcode) => {
    Object.assign(fixture, { country, currency, postcode });
    const user = userEvent.setup();
    renderCheckout();
    await user.click(screen.getByRole('button', { name: 'Add New' }));
    await user.type(screen.getByLabelText('Label'), 'Home');
    await user.click(screen.getByRole('button', { name: 'Pick address' }));
    await user.click(screen.getByRole('button', { name: 'Save Address' }));
    await waitFor(() => expect(apiClient.post).toHaveBeenCalledWith('/addresses', expect.objectContaining({
      country, postalCode: postcode, latitude: -37.8, longitude: 144.9,
    })));
  });
});
