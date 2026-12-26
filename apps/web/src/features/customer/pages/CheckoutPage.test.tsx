import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen, waitFor, cleanup } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter } from 'react-router';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { apiClient } from '@/shared/services/api-client';
import CheckoutPage from './CheckoutPage';

const fixture = vi.hoisted(() => ({ country: 'AU', currency: 'AUD', postcode: '3000', savedCountry: '', serviceDate: '' }));
vi.mock('@/app/store/cart-store', () => ({ useCartStore: () => ({
  chefId: 'chef-1', chef: { businessName: 'Test Kitchen', currency: fixture.currency },
  items: [{ id: 'item-1', serviceDate: fixture.serviceDate, menuItemId: 'menu-1', name: 'Lunch', quantity: 1, price: 25 }],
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
  fixture.savedCountry = "";
  fixture.serviceDate = "";
  vi.spyOn(apiClient, 'get').mockImplementation(async (path) => {
    if (path === '/addresses') return fixture.savedCountry ? [{
      id: 'saved-1', label: 'Home', line1: '10 Test Street', city: 'Test City',
      state: 'Test State', postalCode: '1010', country: fixture.savedCountry,
      latitude: -36.8, longitude: 174.7, isDefault: true,
    }] : [];
    if (path.includes('delivery-slots')) return {
      slotsEnabled: !!fixture.serviceDate,
      slots: fixture.serviceDate ? [
        { date: fixture.serviceDate, slot: 'dinner', label: 'Dinner', window: '18:00–20:00', available: true },
        { date: '2027-01-11', slot: 'lunch', label: 'Lunch', window: '12:00–14:00', available: true },
        { date: fixture.serviceDate, slot: 'lunch', label: 'Lunch', window: '11:00–13:00', available: false },
      ] : [],
    };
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

describe('checkout prevents cross-market delivery', () => {
  it.each([['AU', 'AUD', 'NZ'], ['NZ', 'NZD', 'AU'], ['IN', 'INR', 'AU']])(
    'explains a foreign saved address for a %s kitchen (%s)' , async (country, currency, savedCountry) => {
      Object.assign(fixture, { country, currency, savedCountry });
      renderCheckout();
      expect(await screen.findByRole('alert')).toHaveTextContent("Choose an address in the kitchen's country or select pickup.");
      expect(screen.getByRole('button', { name: /Place Order/ })).toBeDisabled();
    }
  );
  it.each([['AU', 'AUD', '560001'], ['NZ', 'NZD', '101'], ['IN', 'INR', '3000']])(
    'rejects a postcode with the wrong length for %s', async (country, currency, postcode) => {
      Object.assign(fixture, { country, currency, postcode });
      const user = userEvent.setup();
      renderCheckout();
      await user.click(screen.getByRole('button', { name: 'Add New' }));
      await user.type(screen.getByLabelText('Label'), 'Home');
      await user.click(screen.getByRole('button', { name: 'Pick address' }));
      await user.click(screen.getByRole('button', { name: 'Save Address' }));
      expect(await screen.findByText(/Enter a valid .*digit postcode/)).toBeInTheDocument();
      expect(vi.mocked(apiClient.post).mock.calls.filter(([path]) => path === '/addresses')).toHaveLength(0);
    }
  );
});

it('only offers open windows for the cart date', async () => {
  fixture.serviceDate = '2027-01-10';
  renderCheckout();
  expect(await screen.findByText('18:00–20:00')).toBeTruthy();
  expect(screen.queryByText('12:00–14:00')).toBeNull();
  expect(screen.queryByText('11:00–13:00')).toBeNull();
  expect(screen.queryByRole('radio', { name: /as soon as possible/i })).toBeNull();
});

it.each(['AUD', 'NZD'])('shows the Stripe checkout for %s without the India payment notice', (currency) => {
  fixture.currency = currency;
  renderCheckout();
  expect(screen.getByText('Secure checkout with Stripe')).toBeTruthy();
  expect(screen.queryByText(/Pay securely via UPI/)).toBeNull();
});
