import { useEffect, useState } from 'react';
import { AppState, Linking, Platform } from 'react-native';
import * as Notifications from 'expo-notifications';
import type { AxiosInstance } from 'axios';
import { bindPushSession } from './push-session';
import { deviceTokenPath, getRawFCMToken, registerDeviceTokenSafe } from './usePushToken';
import type { Audience } from './notification-route';

type Data = Record<string, unknown>;

function payload(notification: Notifications.Notification): Data {
  const { content, trigger } = notification.request;
  // Direct FCM messages can put custom fields on the Android RemoteMessage.
  const remote = (trigger as { remoteMessage?: { data?: Data } } | null)?.remoteMessage?.data;
  return { ...remote, ...content.data };
}

export function startMobilePush(
  api: AxiosInstance,
  app: Audience,
  refresh: (data: Data) => void,
  open: (data: Data, action: string) => void,
) {
  let stopped = false;
  let registered = false;
  let registering = false;
  let unsubscribe: (() => void) | undefined;
  let handled: string | undefined;
  let write = Promise.resolve();

  function save(token: string) {
    write = write.then(async () => {
      if (!stopped) registered = await registerDeviceTokenSafe(api, token);
    });
    return write;
  }

  function respond(response: Notifications.NotificationResponse) {
    const key = response.notification.request.identifier + ':' + response.actionIdentifier;
    if (stopped || handled === key) return;
    handled = key;
    const data = payload(response.notification);
    refresh(data);
    open(data, response.actionIdentifier);
    void Notifications.clearLastNotificationResponseAsync().catch(() => {});
  }

  // Subscribe synchronously. A denied prompt or failed registration must never
  // disable notification interactions or install listeners after logout.
  const taps = Notifications.addNotificationResponseReceivedListener(respond);
  const received = Notifications.addNotificationReceivedListener(notification => {
    refresh(payload(notification));
    void Notifications.getBadgeCountAsync()
      .then(async count => { if (!stopped) await Notifications.setBadgeCountAsync(count + 1); })
      .catch(() => {});
  });
  void Notifications.getLastNotificationResponseAsync().then(last => {
    if (last && !handled) respond(last);
  }).catch(() => {});

  async function register() {
    if (stopped || registering || registered) return;
    registering = true;
    try {
      if (Platform.OS === 'android') {
        if (app === 'vendor') {
          await Notifications.setNotificationChannelAsync('new-orders', {
            name: 'New orders', importance: Notifications.AndroidImportance.MAX,
            vibrationPattern: [0, 250, 250, 250],
          });
        } else {
          await Notifications.setNotificationChannelAsync('promotions', {
            name: 'Promotions', importance: Notifications.AndroidImportance.DEFAULT,
          });
        }
      }
      if (stopped) return;
      const token = await getRawFCMToken();
      if (stopped || !token) return;
      if (!unsubscribe) {
        const rotated = (next: string) => {
          if (stopped) return;
          registered = false;
          void save(next);
        };
        if (Platform.OS === 'ios') {
          const { getMessaging, onTokenRefresh } = await import('@react-native-firebase/messaging');
          if (stopped) return;
          unsubscribe = onTokenRefresh(getMessaging(), rotated);
        } else {
          const sub = Notifications.addPushTokenListener(event => rotated(event.data));
          unsubscribe = () => sub.remove();
        }
      }
      await save(token);
    } catch {
      console.warn('[push] Registration unavailable. Will retry on foreground.');
    } finally {
      registering = false;
    }
  }

  const foreground = AppState.addEventListener('change', state => {
    if (state === 'active') void register();
  });
  void register();
  function stop() {
    if (stopped) return;
    stopped = true;
    foreground.remove();
    unsubscribe?.();
    received.remove();
    taps.remove();
  }
  bindPushSession(async () => {
    stop();
    try {
      await write;
      const config = { skipAuthFailure: true, timeout: 2000 };
      await api.put(deviceTokenPath(api), { token: '' }, config);
    } catch {
      // Offline sign-out must still remove local credentials.
      console.warn('[push] Could not unregister this device during sign-out');
    }
  });
  return stop;
}

// Read only. A dismissed prompt is never repeated on inbox visits.
export function usePushSettings() {
  const [blocked, setBlocked] = useState(false);
  useEffect(() => {
    let active = true;
    function check() {
      void Notifications.getPermissionsAsync().then(permission => {
        if (active) setBlocked(!permission.granted);
      }).catch(() => {});
    }
    check();
    const sub = AppState.addEventListener('change', state => {
      if (state === 'active') check();
    });
    return () => { active = false; sub.remove(); };
  }, []);
  return blocked ? () => Linking.openSettings() : null;
}
