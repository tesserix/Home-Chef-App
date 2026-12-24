import React from 'react';
import { act, create } from 'react-test-renderer';
import { useBiometricLock } from '../../../packages/mobile-shared/src/hooks/useBiometrics';

jest.mock('react-native-css-interop/jsx-runtime', () => require('react/jsx-runtime'));
jest.mock('react-native-css-interop/jsx-dev-runtime', () => require('react/jsx-dev-runtime'));
let mockChange: (state: string) => unknown;
const mockRemove = jest.fn();
const mockPrompt = jest.fn();
const mockLogout = jest.fn();
const mockSession = { isLoading: false, isAuthenticated: true, biometricsEnabled: true };
jest.mock('react-native', () => ({
  AppState: {
    currentState: 'active',
    addEventListener: (_: string, cb: typeof mockChange) => {
      mockChange = cb;
      return { remove: mockRemove };
    },
  },
}));
jest.mock('expo-local-authentication', () => ({
  hasHardwareAsync: async () => true,
  isEnrolledAsync: async () => true,
  authenticateAsync: () => mockPrompt(),
}));
jest.mock('../../../packages/mobile-shared/src/hooks/useAuth', () => ({
  useAuthStore: () => mockSession,
}));
(globalThis as any).IS_REACT_ACT_ENVIRONMENT = true;

let locked = false;
function Screen() {
  locked = useBiometricLock({ onLockout: mockLogout }).isLocked;
  return null;
}
let root: ReturnType<typeof create>;
beforeEach(async () => {
  jest.resetAllMocks();
  mockPrompt.mockResolvedValue({ success: true });
  await act(async () => {
    root = create(<Screen />);
  });
});
afterEach(async () => {
  await act(async () => root.unmount());
});

it('ignores permission prompts and focus changes without leaving the foreground', async () => {
  await act(async () => {
    await mockChange('inactive');
    await mockChange('active');
  });
  expect(mockPrompt).not.toHaveBeenCalled();
});

it('covers the account in background and prompts once, even if Face ID triggers more state changes', async () => {
  let finish!: (value: { success: boolean }) => void;
  const pending = new Promise((resolve) => {
    finish = resolve;
  });
  mockPrompt.mockReturnValue(pending);
  await act(async () => {
    await mockChange('background');
  });
  expect(locked).toBe(true);
  await act(async () => {
    void mockChange('inactive');
    void mockChange('active');
    void mockChange('inactive');
    void mockChange('active');
  });
  expect(mockPrompt).toHaveBeenCalledTimes(1);
  await act(async () => {
    finish({ success: true });
  });
  expect(locked).toBe(false);
  expect(mockLogout).not.toHaveBeenCalled();
});

it('fails closed once on native authentication failure', async () => {
  mockPrompt.mockRejectedValue(new Error('not available'));
  await act(async () => {
    await mockChange('background');
    await mockChange('active');
  });
  expect(mockLogout).toHaveBeenCalledTimes(1);
});

it('ignores a late Face ID failure after signing out', async () => {
  let finish!: (value: { success: boolean }) => void;
  mockPrompt.mockReturnValue(
    new Promise((resolve) => {
      finish = resolve;
    }),
  );
  await act(async () => {
    await mockChange('background');
    void mockChange('active');
  });
  mockSession.isAuthenticated = false;
  await act(async () => {
    root.update(<Screen />);
  });
  await act(async () => {
    finish({ success: false });
  });
  expect(mockLogout).not.toHaveBeenCalled();
  expect(locked).toBe(false);
  expect(mockRemove).toHaveBeenCalledTimes(1);
  mockSession.isAuthenticated = true;
});
