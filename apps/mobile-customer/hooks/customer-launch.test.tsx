import React from 'react';
import { act, create } from 'react-test-renderer';
import RootLayout from '../app/_layout';

jest.mock('react-native-css-interop/jsx-runtime', () => require('react/jsx-runtime'));
jest.mock('react-native-css-interop/jsx-dev-runtime', () => require('react/jsx-dev-runtime'));
const mockSession = {
  isLoading: true,
  accessToken: 'one',
  isAuthenticated: true,
  onboardingComplete: false,
  user: { id: 'a' },
  hydrateFromStorage: jest.fn(),
  setOnboardingComplete: jest.fn(),
};
const mockGet = jest.fn();
const mockHide = jest.fn(async () => {});
const mockReplace = jest.fn();
let mockSegments = ['(tabs)'];
let mockFocus: (state: string) => void;
let mockMounts = 0;
let mockFonts = true;

jest.mock('../global.css', () => ({}));
jest.mock('../hooks/useSavedCarts', () => ({ SavedCartSync: () => null }));
jest.mock('../lib/api', () => ({ api: { get: (...args: unknown[]) => mockGet(...args) } }));
jest.mock('../lib/analytics', () => ({ analytics: null }));
jest.mock('@homechef/mobile-shared/analytics', () => ({ useAnalytics: () => {} }));
jest.mock('../store/auth-store', () => ({
  useAuthStore: Object.assign(
    (select?: (s: typeof mockSession) => unknown) => (select ? select(mockSession) : mockSession),
    { getState: () => mockSession },
  ),
}));
jest.mock('expo-splash-screen', () => ({
  preventAutoHideAsync: async () => {},
  hideAsync: () => mockHide(),
}));
jest.mock('expo-font', () => ({ useFonts: () => [mockFonts, null] }));
jest.mock('@expo-google-fonts/geist/600SemiBold', () => ({}));
jest.mock('@expo-google-fonts/geist/700Bold', () => ({}));
jest.mock('@expo-google-fonts/inter/400Regular', () => ({}));
jest.mock('@expo-google-fonts/inter/500Medium', () => ({}));
jest.mock('@expo-google-fonts/inter/600SemiBold', () => ({}));
jest.mock('expo-router', () => ({
  router: { replace: (path: string) => mockReplace(path) },
  useSegments: () => mockSegments,
  Stack: function Stack() {
    require('react').useEffect(() => {
      mockMounts++;
    }, []);
    return null;
  },
}));
jest.mock('react-native', () => ({
  View: 'View',
  Text: 'Text',
  Pressable: 'Pressable',
  ActivityIndicator: 'Spinner',
  StyleSheet: { absoluteFill: {} },
  Platform: { OS: 'ios' },
  AppState: {
    addEventListener: (_: string, f: typeof mockFocus) => {
      mockFocus = f;
      return { remove: jest.fn() };
    },
  },
}));
jest.mock('react-native-gesture-handler', () => ({ GestureHandlerRootView: 'Gesture' }));
jest.mock('expo-notifications', () => ({
  setNotificationHandler: jest.fn(),
  requestPermissionsAsync: async () => ({ status: 'denied' }),
}));
jest.mock('@homechef/mobile-shared', () => ({ OfflineBanner: () => null }));
jest.mock('@homechef/mobile-shared/theme', () => ({ customerColors: { coral: {}, charcoal: {} } }));
jest.mock('@homechef/mobile-shared/auth', () => ({
  AuthProvider: 'Auth',
  ensureFreshInstallReset: async () => {},
}));
jest.mock('@homechef/mobile-shared/mfa', () => ({ MFAGateProvider: 'MFA' }));
jest.mock('@homechef/mobile-shared/ui', () => ({
  DialogProvider: 'Dialog',
  ToastProvider: 'Toast',
}));
jest.mock('@homechef/mobile-shared/hooks', () => ({
  useBiometricLock: () => ({ isLocked: false }),
  getRawFCMToken: async () => null,
}));

(globalThis as any).IS_REACT_ACT_ENVIRONMENT = true;
let root: ReturnType<typeof create>;
async function render() {
  await act(async () => {
    root.update(<RootLayout />);
  });
}
beforeEach(async () => {
  jest.clearAllMocks();
  mockSegments = ['(tabs)'];
  mockMounts = 0;
  mockFonts = false;
  Object.assign(mockSession, { isLoading: true, accessToken: 'one', onboardingComplete: false });
  await act(async () => {
    root = create(<RootLayout />);
  });
});
afterEach(async () => {
  await act(async () => root.unmount());
});

it('waits for hydration and fonts, then resumes repeatedly without remounting or routing', async () => {
  mockFonts = true;
  await render();
  expect(mockMounts).toBe(0);
  expect(mockHide).not.toHaveBeenCalled();
  mockSession.isLoading = false;
  mockSession.onboardingComplete = true;
  await render();
  for (let i = 0; i < 10; i++) {
    await act(async () => {
      mockFocus('background');
      mockFocus('inactive');
      mockFocus('active');
    });
    await render();
  }
  expect(mockMounts).toBe(1);
  expect(mockHide).toHaveBeenCalledTimes(1);
  expect(mockGet).not.toHaveBeenCalled();
  expect(mockReplace).not.toHaveBeenCalled();
});

it('ignores a late setup response from an earlier session and preserves the active step', async () => {
  let finish!: (body: unknown) => void;
  mockGet
    .mockReturnValueOnce(
      new Promise((resolve) => {
        finish = resolve;
      }),
    )
    .mockResolvedValueOnce({ data: { onboardingCompleted: false } });
  mockFonts = true;
  mockSession.isLoading = false;
  await render();
  mockSession.accessToken = 'two';
  await render();
  mockSegments = ['(onboarding)', 'address'];
  await render();
  await act(async () => {
    finish({ data: { onboardingCompleted: true } });
  });
  expect(mockSession.setOnboardingComplete).not.toHaveBeenCalled();
  expect(mockReplace.mock.calls).toEqual([['/(onboarding)/user-info']]);
  mockSession.onboardingComplete = true;
  await render();
  await render();
  expect(mockReplace.mock.calls).toEqual([['/(onboarding)/user-info'], ['/(tabs)']]);
  expect(mockMounts).toBe(1);
});
