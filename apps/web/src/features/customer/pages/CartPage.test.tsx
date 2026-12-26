import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen } from '@testing-library/react';
import { MemoryRouter } from 'react-router';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { useCartStore } from '@/app/store/cart-store';
import CartPage from './CartPage';

// The cart page must render with items in it. It regressed to a blank
// error-boundary screen in production, and nothing caught it: typecheck passed
// and no test ever mounted this page with a populated cart.

vi.mock('@/app/providers/AuthProvider', () => ({
  useAuth: () => ({ isAuthenticated: true, user: { id: 'u1' } }),
}));

// The page loads the legacy kitchen currency and fee quote; the real client drags in
// Firebase auth, which rejects after teardown and fails the run.
vi.mock('@/shared/services/api-client', () => ({
  apiClient: {
    get: vi.fn().mockResolvedValue({ currency: 'NZD' }),
    post: vi.fn().mockResolvedValue({ effectiveDeliveryFee: 0, platformFee: 0, total: 840 }),
  },
}));

function renderCart() {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={qc}>
      <MemoryRouter>
        <CartPage />
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

describe('CartPage', () => {
  beforeEach(() => {
    useCartStore.getState().clearCart();
  });

  it('renders the empty state', () => {
    renderCart();
    expect(screen.getByText(/your cart is empty/i)).toBeInTheDocument();
  });

  it.each(['AUD', 'INR', undefined])('renders a populated cart and resolves a missing currency (%s)', async (currency) => {
    const chef = { currency, id: 'chef-1', businessName: 'Saffron Home Kitchen' };
    useCartStore.getState().setChef(chef as never);
    useCartStore.getState().addItem(
      {
        id: 'item-1',
        chefId: 'chef-1',
        name: 'Mutton Rogan Josh',
        price: 420,
        description: '',
        imageUrl: '',
      } as never,
      2,
    );

    renderCart();

    expect(await screen.findByText(/your cart/i)).toBeInTheDocument();
    expect(screen.getByText('Estimated total · ' + (currency ?? 'NZD'))).toBeInTheDocument();
    expect(screen.getByText(/mutton rogan josh/i)).toBeInTheDocument();
    // The affordance that regressed.
    expect(screen.getByRole('button', { name: /clear cart/i })).toBeInTheDocument();
  });
});
