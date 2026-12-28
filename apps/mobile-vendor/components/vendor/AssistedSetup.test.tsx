import { jest, it, expect } from '@jest/globals';
import React from 'react';
import { act, create } from 'react-test-renderer';
import { AssistedSetup } from './AssistedSetup';
import { api } from '../../lib/api';

jest.mock('react-native', () => ({
  Modal: 'Modal', ActivityIndicator: 'ActivityIndicator', Image: 'Image', TextInput: 'TextInput',
  Pressable: 'Pressable', ScrollView: 'ScrollView', Text: 'Text', View: 'View',
  StyleSheet: { create: (x: unknown) => x },
}));
jest.mock('react-native-safe-area-context', () => ({ SafeAreaView: 'SafeAreaView' }));
jest.mock('expo-image-picker', () => ({}));
jest.mock('expo-image-manipulator', () => ({}));
jest.mock('@homechef/mobile-shared/api', () => ({}));
jest.mock('@homechef/mobile-shared/theme', () => ({ theme: { colors: { ink: {}, herb: {}, mist: {} } } }));
jest.mock('../../lib/api', () => ({ api: { get: jest.fn(), post: jest.fn() } }));
jest.mock('../../store/onboarding-store', () => ({}));

it('restores a paused checkpoint and resumes only on request, then polls to review', async () => {
  (globalThis as typeof globalThis & { IS_REACT_ACT_ENVIRONMENT: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  jest.useFakeTimers();
  const draft = {
    id: 'saved', revision: 7, state: 'paused',
    plan: { step: 1, notes: 'Mild', currency: 'AUD', description: 'Our story',
      items: [{ name: 'Dal', price: 8, size: 'Cup', serves: 1, photos: ['one'] }] },
  };
  let state = draft;
  jest.mocked(api.get).mockImplementation(async path => ({
    data: path.includes('/photos/') ? { jpeg: 'preview' } : state,
  }) as never);
  jest.mocked(api.post).mockResolvedValueOnce({ data: { ...draft, state: 'running', revision: 8 } } as never);
  let screen!: ReturnType<typeof create>;
  try {
    await act(async () => { screen = create(<AssistedSetup currency="AUD" pending />); });
    const progress = () => screen.root.findByProps({ accessibilityRole: 'progressbar' }).props.accessibilityValue.now;
    const press = async (label: string) => {
      const button = screen.root.findByProps({ children: label }).parent!;
      await act(async () => { button.props.onPress(); });
    };
    await press('Review setup drafts');
    expect(progress()).toBe(50);
    expect(JSON.stringify(screen.toJSON())).toContain('Continue with Dal?');
    expect(api.post).not.toHaveBeenCalled();
    await press('Authorise and resume');
    expect(api.post).toHaveBeenCalledWith('/chef/onboarding/docket', expect.objectContaining({ revision: 7, action: 'run' }));
    state = { ...draft, revision: 9, state: 'ready' };
    await act(async () => { jest.advanceTimersByTime(3000); });
    expect(progress()).toBe(100);
    expect(JSON.stringify(screen.toJSON())).toContain('Review your drafts');
  } finally {
    await act(async () => screen?.unmount());
    jest.useRealTimers();
  }
});
