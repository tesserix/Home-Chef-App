import React from 'react';
import { afterEach, expect, it, jest } from '@jest/globals';
import { act, create } from 'react-test-renderer';
import type { BottomTabBarProps } from 'expo-router/tabs';

jest.mock('react-native-css-interop/jsx-runtime', () => require('react/jsx-runtime'));
jest.mock('react-native-css-interop/jsx-dev-runtime', () => require('react/jsx-dev-runtime'));
jest.mock('react-native', () => ({ Platform: { OS: 'ios', select: (options: { ios?: unknown; default?: unknown }) => options.ios ?? options.default }, Pressable: 'Pressable', Text: 'Text', View: 'View', StyleSheet: { create: (styles: unknown) => styles, hairlineWidth: 1 } }));
jest.mock('react-native-safe-area-context', () => ({ useSafeAreaInsets: () => ({ bottom: 0 }) }));
jest.mock('lucide-react-native', () => new Proxy({}, { get: (_, name) => String(name) }));
jest.mock('./DockCartPill', () => ({ CartFab: () => null }));
import { Dock } from './Dock';

(globalThis as typeof globalThis & { IS_REACT_ACT_ENVIRONMENT: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
let screen: ReturnType<typeof create> | undefined;
afterEach(async () => { if (screen) await act(async () => screen?.unmount()); });

it.each([false, true])('honors tab press cancellation (%s) and navigates by route key', async (prevented) => {
  const emit = jest.fn((_event: unknown) => ({ defaultPrevented: prevented }));
  const navigateToTab = jest.fn();
  const props = {
    state: { index: 0, routes: [{ key: 'home-key', name: 'index' }, { key: 'orders-key', name: 'orders' }] },
    descriptors: { 'home-key': { options: { title: 'Home' } }, 'orders-key': { options: { title: 'Orders' } } },
    emitter: { emit }, navigateToTab,
  } as unknown as BottomTabBarProps;
  await act(async () => { screen = create(<Dock {...props} />); });
  const tabs = screen!.root.findAllByProps({ accessibilityRole: 'tab' });
  await act(async () => tabs[0]!.props.onPress());
  expect(navigateToTab).not.toHaveBeenCalled();
  await act(async () => tabs[1]!.props.onPress());
  expect(emit).toHaveBeenLastCalledWith({ type: 'tabPress', target: 'orders-key', canPreventDefault: true });
  if (prevented) expect(navigateToTab).not.toHaveBeenCalled();
  else expect(navigateToTab).toHaveBeenCalledWith('orders-key');
});
