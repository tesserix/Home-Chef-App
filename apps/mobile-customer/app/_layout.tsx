import { SavedCartSync } from '../hooks/useSavedCarts';
import '../global.css';

import { useEffect, useRef, useState } from 'react';
import { ActivityIndicator, AppState, type AppStateStatus, Platform, View, Text, Pressable, StyleSheet } from 'react-native';
import { GestureHandlerRootView } from 'react-native-gesture-handler';
import { KeyboardProvider } from 'react-native-keyboard-controller';
import { Stack, router, useSegments } from 'expo-router';
import { OfflineBanner } from '@homechef/mobile-shared';
import * as Notifications from 'expo-notifications';
import {
  QueryClient,
  QueryClientProvider,
  focusManager,
} from '@tanstack/react-query';
import { AuthProvider, ensureFreshInstallReset } from '@homechef/mobile-shared/auth';
import { MFAGateProvider } from '@homechef/mobile-shared/mfa';
import { api as apiClient } from '../lib/api';
import { analytics } from '../lib/analytics';
import { useAnalytics } from '@homechef/mobile-shared/analytics';
import { useAuthStore } from '../store/auth-store';
import { useBiometricLock } from '@homechef/mobile-shared/hooks';
import { getRawFCMToken, registerDeviceTokenSafe } from '@homechef/mobile-shared/hooks';
import { api } from '../lib/api';
import * as SplashScreen from 'expo-splash-screen';
import { useFonts } from 'expo-font';
import { Geist_600SemiBold } from '@expo-google-fonts/geist/600SemiBold';
import { Geist_700Bold } from '@expo-google-fonts/geist/700Bold';
import { Inter_400Regular } from '@expo-google-fonts/inter/400Regular';
import { Inter_500Medium } from '@expo-google-fonts/inter/500Medium';
import { Inter_600SemiBold } from '@expo-google-fonts/inter/600SemiBold';
import { customerColors } from '@homechef/mobile-shared/theme';
import { DialogProvider, ToastProvider } from '@homechef/mobile-shared/ui';
import { customerRedirect, readSetupStatus } from '../lib/customer-route';

// Keep the native launch image until fonts and credentials are both ready.
void SplashScreen.preventAutoHideAsync().catch(() => {});

const queryClient = new QueryClient({
  defaultOptions: {
    queries: { staleTime: 1000 * 60 * 5, retry: 2 },
  },
});

// Set global notification handler at module level — before any notification arrives.
Notifications.setNotificationHandler({
  handleNotification: async () => ({
    // SDK 53 split shouldShowAlert into banner + list; keep the legacy field
    // for older runtimes and add the new required ones.
    shouldShowAlert: true,
    shouldShowBanner: true,
    shouldShowList: true,
    shouldPlaySound: true,
    shouldSetBadge: true,
  }),
});

export default function RootLayout() {
  // Load Geist + Inter at boot. Until they resolve, every Text falls back to the
  // OS system font (San Francisco / Roboto) and the brand's geometric-sans
  // identity is absent — so we hold an opaque splash over the first frames to
  // avoid a visible System→Geist/Inter snap. Weight is encoded in the family key
  // ('Inter-Medium') because RN doesn't reliably honor fontWeight on custom fonts.
  const [fontsLoaded, fontError] = useFonts({
    Geist: Geist_600SemiBold, // default Geist = 600 (display)
    'Geist-Bold': Geist_700Bold,
    Inter: Inter_400Regular, // default Inter = 400 (body)
    'Inter-Medium': Inter_500Medium,
    'Inter-SemiBold': Inter_600SemiBold,
  });

  const { isAuthenticated, isLoading, accessToken, onboardingComplete, hydrateFromStorage } =
    useAuthStore();
  const setOnboardingComplete = useAuthStore((s) => s.setOnboardingComplete);
  const segments = useSegments();
  // Never reuse a guest or previous sign-in's completed status check.
  const [checkedSession, setCheckedSession] = useState<string | null>(null);
  const [failedSession, setFailedSession] = useState<string | null>(null);
  const [attempt, retry] = useState(0);
  const pendingRedirect = useRef<string | null>(null);

  // Cleanup ref for push subscription teardown.
  const pushCleanupRef = useRef<(() => void) | null>(null);
  // Whether a token is already registered for this session — guards the
  // AppState reattempt below so it doesn't re-register on every foreground.
  const tokenRegisteredRef = useRef(false);

  useEffect(() => {
    // Fresh-install guard MUST run (and finish) before hydrateFromStorage reads
    // the Keychain: a reinstall leaves stale access/session tokens behind that
    // hydrate would otherwise treat as "signed in", skipping login. On a normal
    // app restart the guard is a no-op, preserving stay-logged-in (#428/#436).
    void (async () => {
      await ensureFreshInstallReset();
      await hydrateFromStorage();
    })();
  }, []);

  // Wire React Query's focusManager to React Native AppState. By default RQ
  // listens for the web `visibilitychange` event, which never fires in RN — so
  // refetchOnWindowFocus is dead and queries stay on stale data when the app
  // returns from the background (e.g. after the payment sheet, or when
  // the customer switches away while the chef advances their order). Marking the
  // app focused on foreground triggers a refetch of stale active queries, so
  // order status refreshes live instead of only after a full app restart.
  useEffect(() => {
    const sub = AppState.addEventListener('change', (status: AppStateStatus) => {
      focusManager.setFocused(status === 'active');

      // Push reattempt: a user who denied the permission prompt and later
      // granted it in Settings gets registered on the next foreground,
      // without a second prompt (getRawFCMToken only prompts when the
      // status isn't already decided) and without re-registering once
      // already registered this session.
      if (
        status === 'active' &&
        !tokenRegisteredRef.current &&
        useAuthStore.getState().isAuthenticated
      ) {
        void getRawFCMToken().then((token) => {
          if (!token) return;
          void registerDeviceTokenSafe(api, token).then((ok) => {
            tokenRegisteredRef.current = ok;
          });
        });
      }
    });
    return () => sub.remove();
  }, []);

  // Wipe the React Query cache whenever the signed-in identity changes (logout,
  // or login as a different user). Without this, the previous user's cached
  // profile/orders/addresses leak into the next session until staleTime expires
  // — e.g. log out as A, sign up as B, and B briefly sees A's account.
  const userId = useAuthStore((s) => s.user?.id ?? null);
  useAnalytics(analytics, isLoading ? undefined : userId, segments);
  const prevUserIdRef = useRef<string | null>(userId);
  useEffect(() => {
    if (prevUserIdRef.current !== userId) {
      queryClient.clear();
      prevUserIdRef.current = userId;
    }
  }, [userId]);

  // useBiometricLock internally waits for isLoading === false before registering
  // the AppState listener — safe to call unconditionally here.
  const [unlockFailed, setUnlockFailed] = useState(false);
  const { isLocked, retryUnlock } = useBiometricLock({
    onLockout: () => setUnlockFailed(true),
  });
  useEffect(() => {
    if (!isLocked) setUnlockFailed(false);
  }, [isLocked]);

  // Register Android channels and FCM token after auth is confirmed.
  useEffect(() => {
    if (!isAuthenticated || isLoading) return;

    async function setupPushNotifications(): Promise<void> {
      // Request push notification permissions.
      const { status } = await Notifications.requestPermissionsAsync();
      if (status !== 'granted') return;

      // Android channels MUST be created before first notification arrives.
      if (Platform.OS === 'android') {
        await Notifications.setNotificationChannelAsync('order-updates', {
          name: 'Order Updates',
          importance: Notifications.AndroidImportance.HIGH,
          // No sound key → default notification sound. Passing the string
          // 'default' makes expo-notifications look for a bundled custom sound
          // file named 'default' and log a dev warning when it's absent.
          vibrationPattern: [0, 250, 250, 250],
        });
        await Notifications.setNotificationChannelAsync('promotions', {
          name: 'Promotions',
          importance: Notifications.AndroidImportance.DEFAULT,
        });
      }

      // Register FCM token with the API.
      const token = await getRawFCMToken();
      if (token) {
        tokenRegisteredRef.current = await registerDeviceTokenSafe(api, token);
      }

      // Handle FCM token rotation.
      const tokenSub = Notifications.addPushTokenListener((event) => {
        void registerDeviceTokenSafe(api, event.data).then((ok) => {
          tokenRegisteredRef.current = ok;
        });
      });

      // Increment badge on foreground notification receipt.
      const notifSub = Notifications.addNotificationReceivedListener(async () => {
        const current = await Notifications.getBadgeCountAsync();
        await Notifications.setBadgeCountAsync(current + 1);
      });

      // Deep link routing on notification tap.
      const responseSub = Notifications.addNotificationResponseReceivedListener(
        (response) => {
          const data = response.notification.request.content.data as Record<
            string,
            string
          >;
          // Accept both key casings: the backend sends snake_case `order_id` on
          // newer notifications (order_voided, #694) and camelCase `orderId` on
          // others. Reading either keeps a tap from silently falling through.
          const orderId = data?.order_id ?? data?.orderId;
          const type = data?.type ?? '';
          // Any order-scoped notification opens the order. Previously only the
          // (never-actually-sent) `order_update` type routed, so real order pushes
          // — status changes, and the void apology — landed nowhere. Match on the
          // presence of an order id + an order-ish type instead.
          // Order-scoped types (including the payment result, which carries the
          // same orderId) open the order. `payment_*` does not start with
          // "order", so without it here a payment push tapped nowhere.
          if (orderId && (type === '' || type.startsWith('order') || type.startsWith('payment'))) {
            router.push(`/order/${orderId}`);
          } else if (type === 'loyalty_earned' || type === 'loyalty_redeemed') {
            router.push('/loyalty');
          } else if (type === 'referral_rewarded') {
            router.push('/referral');
          } else if (data?.chefId && type === 'weekly_menu_published') {
            // A favorited chef dropped a new weekly menu (#239) → open the chef.
            router.push(`/chef/${data.chefId}`);
          }
        }
      );

      pushCleanupRef.current = () => {
        tokenSub.remove();
        notifSub.remove();
        responseSub.remove();
      };
    }

    setupPushNotifications().catch((err: unknown) => {
      console.warn('[push] Setup failed', err);
    });

    return () => {
      if (pushCleanupRef.current) {
        pushCleanupRef.current();
        pushCleanupRef.current = null;
      }
      tokenRegisteredRef.current = false;
    };
  }, [isAuthenticated, isLoading]);

  // Reconcile onboarding state with the server whenever the user is authenticated
  // but the device flag says not-onboarded. A returning user (who onboarded on a
  // previous session, then logged out — which clears the local flag) has
  // OnboardingCompleted=true server-side, so we restore the flag and skip setup
  // instead of forcing them through the wizard again and losing their details.
  useEffect(() => {
    let cancelled = false;
    if (isLoading || !isAuthenticated || !accessToken || onboardingComplete) {
      setCheckedSession(null);
      return;
    }
    const current = () => !cancelled && useAuthStore.getState().accessToken === accessToken;
    setFailedSession(null);
    void readSetupStatus(
      async () => (await api.get('/v1/customer/onboarding/status', { timeout: 8000 })).data,
      undefined,
      current,
    ).then(async (completed) => {
      if (!current()) return;
      if (completed) await setOnboardingComplete(true);
      else setCheckedSession(accessToken);
    }).catch(() => {
      // The API interceptor owns expired credentials. Never interpret an
      // unavailable profile as a request to onboard again.
      if (current()) setFailedSession(accessToken);
    });
    return () => {
      cancelled = true;
    };
  }, [accessToken, isAuthenticated, isLoading, onboardingComplete, setOnboardingComplete, attempt]);

  const checking = isAuthenticated && !!accessToken && !onboardingComplete &&
    checkedSession !== accessToken && segments[0] !== 'account-paused' &&
    segments[0] !== '(onboarding)';
  const redirect = customerRedirect(segments as string[], {
    authenticated: isAuthenticated,
    completed: onboardingComplete,
    checked: !!accessToken && checkedSession === accessToken,
  });

  useEffect(() => {
    if ((!fontsLoaded && !fontError) || isLoading || isLocked) return;
    const target = redirect;
    // Expo Router may emit multiple renders before a replace is committed.
    if (target === pendingRedirect.current) return;
    pendingRedirect.current = target;
    if (target) router.replace(target);
  }, [fontsLoaded, fontError, isLoading, isLocked, redirect]);

  // Don't mount guest queries or screens while restoring the previous account.
  // If a font file cannot load, the system font still allows sign-in.
  const ready = (fontsLoaded || !!fontError) && !isLoading;
  useEffect(() => {
    if (ready) void SplashScreen.hideAsync().catch(() => {});
  }, [ready]);
  if (!ready) return null;

  return (
    // GestureHandlerRootView must wrap the whole app so @gorhom/bottom-sheet's
    // GestureDetector (used by the live order-tracking sheet, app/order/[id]/track.tsx)
    // works. The shared <Sheet> primitive (e.g. the "Show my plan" sheet on the
    // chef page) no longer needs a BottomSheetModalProvider — it's built on a
    // plain React Native Modal (see packages/mobile-shared/src/ui/SheetBase.tsx),
    // not gorhom's BottomSheetModal.
    <GestureHandlerRootView style={{ flex: 1 }}>
<KeyboardProvider>
      <AuthProvider
        bffUrl={process.env.EXPO_PUBLIC_BFF_URL ?? ''}
        pool={process.env.EXPO_PUBLIC_AUTH_POOL ?? 'customer'}
      >
        <QueryClientProvider client={queryClient}>
          <SavedCartSync />
          <ToastProvider>
            {/* One branded Dialog for the whole app, replacing Alert.alert. */}
            <DialogProvider accentColor={customerColors.coral.DEFAULT}>
              {/* Two-factor: covers the app while a challenge is pending, since
                  every other request 403s until it is answered. */}
              <MFAGateProvider
                api={apiClient}
                accentColor={customerColors.coral.DEFAULT}
                onSignOut={() => {
                  void useAuthStore.getState().logout();
                }}
              >
                <View style={{ flex: 1 }}>
                  <OfflineBanner />
                  <Stack screenOptions={{ headerShown: false }} />
                  {(isLocked || checking || !!redirect) && (
                    <View
                      accessibilityViewIsModal
                      style={[StyleSheet.absoluteFill, { backgroundColor: customerColors.canvas, alignItems: 'center', justifyContent: 'center' }]}
                    >
                      {isLocked && unlockFailed ? (
                        <>
                          <Text>Your account is locked.</Text>
                          <Pressable accessibilityRole="button" style={{ padding: 16 }} onPress={() => {
                            setUnlockFailed(false);
                            void retryUnlock();
                          }}>
                            <Text>Unlock</Text>
                          </Pressable>
                          <Pressable accessibilityRole="button" style={{ padding: 16 }} onPress={() => void useAuthStore.getState().logout()}>
                            <Text>Sign out</Text>
                          </Pressable>
                        </>
                      ) : !isLocked && checking && failedSession === accessToken ? (
                        <>
                          <Text>We couldn’t check your profile.</Text>
                          <Pressable accessibilityRole="button" onPress={() => {
                            setFailedSession(null);
                            retry((value) => value + 1);
                          }} style={{ padding: 16 }}>
                            <Text style={{ fontWeight: '600' }}>Try again</Text>
                          </Pressable>
                        </>
                      ) : (
                        <ActivityIndicator accessibilityLabel="Loading your account" color={customerColors.charcoal.DEFAULT} />
                      )}
                    </View>
                  )}
                </View>
              </MFAGateProvider>
            </DialogProvider>
          </ToastProvider>
        </QueryClientProvider>
      </AuthProvider>
</KeyboardProvider>
    </GestureHandlerRootView>
  );
}
