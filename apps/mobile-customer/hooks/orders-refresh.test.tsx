import { afterEach, expect, it, jest } from '@jest/globals';
import React from 'react';
import { act, create } from 'react-test-renderer';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { FlatList } from 'react-native';
import OrdersScreen from '../app/(tabs)/orders';
import { api } from '../lib/api';
import type { Order } from '../types/customer';

jest.mock('react-native-css-interop/jsx-runtime', () => require('react/jsx-runtime'));
jest.mock('react-native-css-interop/jsx-dev-runtime', () => require('react/jsx-dev-runtime'));
jest.mock('react-native', () => ({
  ActivityIndicator: 'ActivityIndicator', FlatList: 'FlatList', Platform: { OS: 'ios' },
  Pressable: 'Pressable', RefreshControl: 'RefreshControl', ScrollView: 'ScrollView',
  StyleSheet: { create: (styles: unknown) => styles }, Text: 'Text', View: 'View',
}));
jest.mock('react-native-safe-area-context', () => ({ SafeAreaView: 'SafeAreaView' }));
jest.mock('expo-router', () => ({ useRouter: () => ({}) }));
jest.mock('lucide-react-native', () => ({}));
jest.mock('../components/navigation/Dock', () => ({ useDockClearance: () => 0 }));
jest.mock('../components/shared/ScreenTitle', () => ({ ScreenTitle: 'ScreenTitle' }));
jest.mock('../components/orders/OrderCard', () => ({}));
jest.mock('../components/GuestGate', () => ({}));
jest.mock('../hooks/useRequireAccount', () => ({ useIsGuest: () => false }));
jest.mock('../lib/hairline', () => ({ HAIRLINE: 1 }));
jest.mock('../store/auth-store', () => ({
  useAuthStore: (select: (state: unknown) => unknown) => select({ user: { id: 'customer' } }),
}));
jest.mock('../lib/api', () => ({ api: { get: jest.fn() } }));

(globalThis as typeof globalThis & { IS_REACT_ACT_ENVIRONMENT: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

let screen: ReturnType<typeof create>;
const client = new QueryClient({ defaultOptions: { queries: { retry: false, gcTime: Infinity } } });
const get = jest.mocked(api.get);
function respond(ids: string[], page = 1, total = ids.length) {
  const data = ids.map(id => ({ id, status: 'delivered', currency: 'AUD', total: 12 }));
  get.mockResolvedValueOnce({ data: { data, pagination: { page, limit: 20, total } } });
}
const list = () => screen.root.findByType(FlatList).props;
const ids = () => list().data.map((order: Order) => order.id);
const refresh = () => list().refreshControl.props.onRefresh();
const filter = (name: string) => screen.root.findByProps({ accessibilityLabel: 'Filter orders: ' + name }).props.onPress();

async function update(action: () => void) {
  await act(async () => { action(); });
  // React Query batches observer notifications on the next timer turn.
  await act(async () => { await new Promise(resolve => setTimeout(resolve, 0)); });
}
const mount = () => update(() => {
  screen = create(<QueryClientProvider client={client}><OrdersScreen /></QueryClientProvider>);
});
afterEach(async () => {
  await act(async () => screen.unmount());
  client.clear();
  get.mockReset();
});

it('keeps unchanged orders through repeated refreshes and reselecting All', async () => {
  const existing = ['a', 'b', 'c', 'd'];
  respond(existing);
  await mount();
  expect(ids()).toEqual(existing);
  for (let i = 0; i < 2; i++) {
    respond(existing);
    await update(refresh);
    expect(ids()).toEqual(existing);
  }
  await update(() => filter('All'));
  expect(ids()).toEqual(existing);
  respond([]);
  await update(() => filter('Active'));
  expect(ids()).toEqual([]);
  await update(() => filter('All'));
  expect(ids()).toEqual(existing);
});

it('retains history on refresh failure and accepts a real empty response', async () => {
  respond(['old']);
  await mount();
  get.mockRejectedValueOnce(new Error('offline'));
  await update(refresh);
  expect(ids()).toEqual(['old']);
  expect(screen.root.findByProps({ accessibilityLabel: 'Retry refreshing orders' })).toBeTruthy();
  get.mockResolvedValueOnce({ data: {} });
  await update(refresh);
  expect(ids()).toEqual(['old']);
  respond(['new', 'old']);
  await update(refresh);
  expect(ids()).toEqual(['new', 'old']);
  respond([]);
  await update(refresh);
  expect(ids()).toEqual([]);
});

it('refreshes from page one after loading more and deduplicates overlapping pages', async () => {
  const first = Array.from({ length: 20 }, (_, i) => String(i));
  respond(first, 1, 22);
  await mount();
  respond(['19', '20'], 2, 22);
  await update(() => list().onEndReached());
  expect(ids()).toEqual([...first, '20']);
  respond(['new', ...first.slice(0, 19)], 1, 22);
  respond(['19', '20'], 2, 22);
  await update(refresh);
  expect(ids()).toEqual(['new', ...first, '20']);
});

it('allows retrying a failed next page without losing the first page', async () => {
  const first = Array.from({ length: 20 }, (_, i) => String(i));
  respond(first, 1, 21);
  await mount();
  get.mockRejectedValueOnce(new Error('offline'));
  await update(() => list().onEndReached());
  expect(ids()).toEqual(first);
  respond(['last'], 2, 21);
  await update(() => list().ListFooterComponent.props.onPress());
  expect(ids()).toEqual([...first, 'last']);
});

it('coalesces repeated pulls and ignores a late response after switching filters', async () => {
  respond(['old']);
  await mount();
  let finish!: () => void;
  const pending = new Promise<void>(resolve => { finish = resolve; });
  get.mockImplementationOnce(async () => {
    await pending;
    return { data: { data: [] } } as never;
  });
  await update(refresh);
  expect(ids()).toEqual(['old']);
  await update(refresh);
  expect(get).toHaveBeenCalledTimes(2);
  respond(['delivered']);
  await update(() => filter('Delivered'));
  expect(ids()).toEqual(['delivered']);
  await update(finish);
  expect(ids()).toEqual(['delivered']);
  await update(() => filter('All'));
  expect(ids()).toEqual(['old']);
});
