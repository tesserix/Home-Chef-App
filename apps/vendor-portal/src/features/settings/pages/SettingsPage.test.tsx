// @vitest-environment jsdom
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { apiClient } from '@/shared/services/api-client';
import SettingsPage from './SettingsPage';

const auth = vi.hoisted(() => ({
  user: { id: 'user', email: 'cook@example.org' }, needsOnboarding: false, logout: vi.fn(),
}));
vi.mock('@/app/providers/AuthProvider', () => ({ useAuth: () => auth }));
vi.mock('@/shared/services/api-client', () => ({ apiClient: { get: vi.fn() } }));
vi.mock('@/shared/services/kitchen-scope', () => ({ currentKitchen: () => undefined }));
vi.mock('./StripeConnectCard', () => ({ StripeConnectCard: () => <p>Stripe payments</p> }));

let root: Root;
let el: HTMLDivElement;
let client: QueryClient;
beforeEach(() => {
  Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true });
  vi.resetAllMocks();
  auth.needsOnboarding = false;
  el = document.createElement('div');
  root = createRoot(el);
  client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
});
afterEach(() => {
  act(() => root.unmount());
  client.clear();
});
function render() {
  act(() => root.render(<MemoryRouter><QueryClientProvider client={client}><SettingsPage /></QueryClientProvider></MemoryRouter>));
}
async function shows(text: string) {
  await vi.waitFor(async () => {
    await act(async () => { await new Promise(resolve => setTimeout(resolve, 10)); });
    expect(el.textContent).toContain(text);
  });
}
it('offers account recovery before any protected fetch for an unlinked login', async () => {
  auth.needsOnboarding = true;
  render();
  await shows('Team & Access');
  expect(el.textContent).toContain(auth.user.email);
  expect(apiClient.get).not.toHaveBeenCalled();
  await act(async () => el.querySelector('button')!.click());
  expect(auth.logout).toHaveBeenCalledOnce();
});
it.each([403, 404])('stops loading on %i without exposing payout controls', async httpStatus => {
  vi.mocked(apiClient.get).mockRejectedValue({ httpStatus });
  render();
  await shows('Team & Access');
  expect(el.querySelector('[role=status]')).toBeNull();
  expect(el.textContent).not.toContain('Stripe payments');
});
it('recovers from a failed request and displays the AU payment card', async () => {
  let failed = true;
  vi.mocked(apiClient.get).mockImplementation(async path => {
    if (path === '/chef/settings') {
      if (failed) throw { httpStatus: 503 };
      return { notifications: {} };
    }
    return { payoutCountry: 'AU' };
  });
  render();
  await shows('Try again');
  failed = false;
  await act(async () => el.querySelector('button')!.click());
  await shows('Stripe payments');
  expect(el.textContent).not.toContain('Set Up Payouts');
  expect(el.querySelector('[role=alert]')).toBeNull();
});

it('keeps the bank payout setup available in India', async () => {
  vi.mocked(apiClient.get).mockImplementation(async path => path === '/chef/settings'
    ? { notifications: {} } : { payoutCountry: 'IN' });
  render();
  await shows('Set Up Payouts');
  expect(el.textContent).not.toContain('Stripe payments');
});
