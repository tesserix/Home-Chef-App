// @vitest-environment jsdom
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { apiClient } from '@/shared/services/api-client';
import { StripeConnectCard } from './StripeConnectCard';

vi.mock('@/shared/services/api-client', () => ({ apiClient: { get: vi.fn(), post: vi.fn(), put: vi.fn() } }));
vi.mock('@/shared/services/kitchen-scope', () => ({ currentKitchen: () => ({ id: 'kitchen' }) }));
vi.mock('@/shared/components/ui/Button', () => ({
  Button: ({ children, onClick, isLoading }: { children: React.ReactNode; onClick: () => void; isLoading?: boolean }) =>
    <button disabled={isLoading} onClick={onClick}>{children}</button>,
}));

let root: Root;
let client: QueryClient;
let container: HTMLDivElement;
const button = (label: string) => Array.from(container.querySelectorAll('button')).find(b => b.textContent?.trim() === label);
async function settled(assertion: () => void) {
  await vi.waitFor(async () => {
    await act(async () => { await new Promise(resolve => setTimeout(resolve, 10)); });
    assertion();
  });
}
async function click(label: string) {
  await settled(() => expect(button(label)?.disabled).toBe(false));
  await act(async () => { button(label)!.click(); await new Promise(resolve => setTimeout(resolve, 10)); });
}
function render() {
  act(() => root.render(<QueryClientProvider client={client}><StripeConnectCard country="AU" /></QueryClientProvider>));
}

beforeEach(() => {
  Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true });
  sessionStorage.clear();
  window.history.replaceState({}, '', '/settings');
  container = document.createElement('div');
  root = createRoot(container);
  client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  vi.mocked(apiClient.get).mockImplementation(async path => path.includes('sandbox')
    ? { country: 'AU', configured: true, directCharges: true, ready: true }
    : { country: 'AU', liveBlocker: 'market_pending' });
});
afterEach(() => {
  act(() => root.unmount());
  client.clear();
  vi.resetAllMocks();
});

it('keeps the live gate separate from a private test payment and restores the test receipt', async () => {
  let paid = false;
  vi.mocked(apiClient.get).mockImplementation(async path => path.includes('sandbox')
    ? { country: 'AU', configured: true, directCharges: true, ready: true, paid }
    : { country: 'AU', liveBlocker: 'market_pending' });
  vi.mocked(apiClient.post).mockImplementation(async () => { paid = true; return { paid }; });
  render();
  await click('Live');
  await settled(() => expect(container.textContent).toContain('Live direct payments are not enabled'));
  expect(button('Connect live Stripe account')).toBeUndefined();
  expect(apiClient.post).not.toHaveBeenCalled();
  await click('Sandbox');
  await click('Pay AUD 12.50 with a test card');
  await settled(() => expect(container.textContent).toContain('Practice payment confirmed'));
  expect(apiClient.post).toHaveBeenCalledExactlyOnceWith('/chef/stripe/sandbox/checkout', {});
  await click('Live');
  await click('Sandbox');
  await settled(() => expect(container.textContent).toContain('Practice payment confirmed'));
  expect(apiClient.post).toHaveBeenCalledTimes(1);
});

it('opens only the guarded live flow on explicit action', async () => {
  vi.mocked(apiClient.get).mockResolvedValue({ country: 'AU', liveAvailable: true, directCharges: true, connected: false });
  vi.mocked(apiClient.post).mockRejectedValue({ httpStatus: 409 });
  window.history.replaceState({}, '', '/settings?done=1');
  render();
  await click('Connect live Stripe account');
  expect(apiClient.post).toHaveBeenCalledExactlyOnceWith('/chef/stripe/connect?environment=live', { country: 'AU' });
  expect(window.location.search).not.toContain('done');
});

it('prefers the sandbox return and refuses mismatched country data', async () => {
  window.history.replaceState({}, '', '/settings?sandbox=done&done=1');
  vi.mocked(apiClient.get).mockResolvedValue({ country: 'NZ', directCharges: true, configured: true, ready: true });
  render();
  await settled(() => expect(container.textContent).toContain('Could not verify'));
  expect(button('Sandbox')?.getAttribute('aria-pressed')).toBe('true');
  expect(apiClient.post).not.toHaveBeenCalled();
});

it('requires explicit activation after live verification and preserves the selected view on reload', async () => {
  vi.mocked(apiClient.get).mockResolvedValue({
    country: 'AU', liveAvailable: true, directCharges: true, connected: true,
    directReady: true, chargesEnabled: true, payoutsEnabled: true, detailsSubmitted: true,
  });
  vi.mocked(apiClient.put).mockResolvedValue({});
  render();
  await click('Live');
  act(() => root.render(null));
  render();
  await settled(() => expect(button('Use Stripe for live orders')).toBeDefined());
  expect(apiClient.put).not.toHaveBeenCalled();
  await click('Use Stripe for live orders');
  expect(apiClient.put).toHaveBeenCalledExactlyOnceWith('/chef/payment-provider?environment=live', { provider: 'stripe' });
});

it('links the existing merchant only on explicit activation without creating a Connect account', async () => {
  vi.mocked(apiClient.get).mockResolvedValue({
    country: 'AU', standalone: true, liveAvailable: true, directCharges: true, connected: false,
    directReady: true, chargesEnabled: true, payoutsEnabled: true, detailsSubmitted: true,
  });
  vi.mocked(apiClient.put).mockResolvedValue({});
  render();
  await click('Live');
  await click('Enable existing Stripe account');
  expect(apiClient.post).not.toHaveBeenCalled();
  expect(apiClient.put).toHaveBeenCalledExactlyOnceWith('/chef/payment-provider?environment=live', { provider: 'stripe', standalone: true });
});

it('offers private setup for the selected NZ kitchen only in Live', async () => {
  vi.mocked(apiClient.get).mockResolvedValue({ country: 'NZ', ownerSetup: true, kitchenId: 'test-kitchen', standalone: true });
  act(() => root.render(<QueryClientProvider client={client}><StripeConnectCard country="NZ" /></QueryClientProvider>));
  expect(container.querySelector('input[type=password]')).toBeNull();
  await click('Live');
  await settled(() => expect(container.textContent).toContain('market=NZ&mode=live&merchant=1&kitchen=test-kitchen'));
  expect(container.querySelectorAll('input[type=password]')).toHaveLength(2);
  expect(apiClient.put).not.toHaveBeenCalled();
  await click('Sandbox');
  expect(container.querySelector('input[type=password]')).toBeNull();
});
