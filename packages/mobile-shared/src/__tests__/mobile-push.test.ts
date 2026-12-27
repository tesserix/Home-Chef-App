import { beforeEach, expect, it, vi } from 'vitest';
import type { AxiosInstance } from 'axios';
import { startMobilePush } from '../hooks/mobile-push';

const mocks = vi.hoisted(() => ({
  response: vi.fn(), remove: vi.fn(), clear: vi.fn(async () => {}), register: vi.fn(),
  tap: { actionIdentifier: 'default', notification: { request: {
    identifier: 'event', content: { data: { order_id: '123' } },
  } } },
}));
vi.mock('react-native', () => ({
  Platform: { OS: 'android' }, AppState: { addEventListener: () => ({ remove: mocks.remove }) },
}));
vi.mock('../hooks/usePushToken', () => ({
  deviceTokenPath: () => '/v1/profile/device-token',
  getRawFCMToken: async () => 'registration', registerDeviceTokenSafe: mocks.register,
}));
vi.mock('expo-notifications', () => ({
  AndroidImportance: { DEFAULT: 3 }, setNotificationChannelAsync: vi.fn(),
  addNotificationReceivedListener: () => ({ remove: mocks.remove }),
  addNotificationResponseReceivedListener: mocks.response,
  addPushTokenListener: () => ({ remove: mocks.remove }),
  getLastNotificationResponseAsync: async () => mocks.tap,
  clearLastNotificationResponseAsync: mocks.clear,
}));

beforeEach(() => {
  vi.clearAllMocks();
  mocks.response.mockReturnValue({ remove: mocks.remove });
  mocks.register.mockResolvedValue(false);
});

it('opens a cold notification once even if the live callback fires and registration fails', async () => {
  const open = vi.fn();
  const stop = startMobilePush({} as AxiosInstance, 'customer', vi.fn(), open);
  await vi.waitFor(() => expect(open).toHaveBeenCalledOnce());
  await vi.waitFor(() => expect(mocks.register).toHaveBeenCalledOnce());
  mocks.response.mock.calls[0]![0](mocks.tap);
  expect(open).toHaveBeenCalledOnce();
  expect(mocks.clear).toHaveBeenCalledOnce();
  stop();
  expect(mocks.remove).toHaveBeenCalledTimes(4);
});

it('clears only the current install on logout and tolerates an offline device', async () => {
  const { endPushSession } = await import('../hooks/push-session');
  const put = vi.fn().mockRejectedValue(new Error('offline'));
  const stop = startMobilePush({ put } as unknown as AxiosInstance, 'customer', vi.fn(), vi.fn());
  await expect(endPushSession()).resolves.toBeUndefined();
  expect(put).toHaveBeenCalledWith('/v1/profile/device-token', { token: '' },
    expect.objectContaining({ skipAuthFailure: true }));
  stop();
});
