import { useEffect, useMemo, useState } from 'react';
import {
  ActionSheetIOS,
  Platform,
  Pressable,
  RefreshControl,
  ScrollView,
  StyleSheet,
  Text,
  View,
} from 'react-native';
import Animated, {
  cancelAnimation,
  Easing,
  FadeInDown,
  useAnimatedStyle,
  useReducedMotion,
  useSharedValue,
  withRepeat,
  withTiming,
} from 'react-native-reanimated';
import { SafeAreaView } from 'react-native-safe-area-context';
import { router } from 'expo-router';
import { Bell, Heart, Users } from 'lucide-react-native';
import {
  useUnreadCount,
  useNotificationSocket,
} from '@homechef/mobile-shared/hooks';
import { api } from '../../lib/api';
import { useQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { theme } from '@homechef/mobile-shared/theme';
import { Skeleton, useAlert } from '@homechef/mobile-shared/ui';
import {
  useVendorDashboard,
  useToggleAcceptingOrders,
  usePauseReceiving,
  useResumeReceiving,
  type PauseMinutes,
} from '../../hooks/useVendorDashboard';
import {
  useVendorPendingOrders,
  useOrderAction,
  useUpdateOrderStatus,
  type Order,
} from '../../hooks/useVendorOrders';
import {
  useExpiringDocuments,
  describeDocumentType,
} from '../../hooks/useExpiringDocuments';
import { useFssaiRequest } from '../../hooks/useFssai';
import { useKitchen } from '../../store/kitchen';
import { usesPlatformPayouts } from '../../lib/payout';
import { useKitchenMarket } from '../../hooks/useKitchenMarket';
import { formatMoney } from '../../lib/format';
import { fssaiDashboardNotice } from '../../lib/fssai';
import { useDismissedNotice } from '../../hooks/useDismissedNotice';
import { useActionRequiredAdminRequests } from '../../hooks/useAdminRequests';
import {
  useChefMealPlanRequests,
  useChefUpcoming,
  type MealPlan,
} from '../../hooks/useMealPlans';
import { useCancellationRequests } from '../../hooks/useCancellations';
import { useAuthStore } from '../../store/auth-store';
import { PendingOrderCard } from '../../components/vendor/PendingOrderCard';
import { orderSourceLabel } from '../../lib/orderSource';
import { weekSummary } from '../../lib/week-summary';
import { useDockClearance } from '../../components/navigation/Dock';
import {
  ActiveOrderCard,
  type ActiveOrderCardOrder,
} from '../../components/vendor/ActiveOrderCard';

// Pull a human-readable display name out of the user object. Falls back
// from `name` → Gmail handle → "Chef". Used by the Zone A command bar.
function deriveDisplayName(
  user: { name?: string; email?: string } | null | undefined,
): string {
  if (user?.name && user.name.trim().length > 0) return user.name.trim();
  const email = user?.email ?? '';
  if (email.includes('@')) {
    const local = email.split('@')[0]?.split('+')[0] ?? '';
    if (local.length > 0) {
      return local
        .split(/[._-]/)
        .filter(Boolean)
        .map((p) => p.charAt(0).toUpperCase() + p.slice(1))
        .join(' ');
    }
  }
  return 'Chef';
}

// Display name for a meal-plan request's customer (first + last, falling back
// to "A customer") — shown on the home ACTION REQUIRED card.
function mealPlanCustomerName(p: MealPlan): string {
  const first = p.customer?.firstName?.trim() ?? '';
  const last = p.customer?.lastName?.trim() ?? '';
  const full = [first, last].filter(Boolean).join(' ');
  return full.length > 0 ? full : 'A customer';
}

// Time-of-day greeting key for the two-line command bar (UI-V2 spec §4).
function deriveGreetingKey(): string {
  const hour = new Date().getHours();
  if (hour < 12) return 'dashboard.goodMorning';
  if (hour < 17) return 'dashboard.goodAfternoon';
  return 'dashboard.goodEvening';
}

function formatMinutesAgo(iso: string): string {
  const created = new Date(iso).getTime();
  if (Number.isNaN(created)) return '';
  const mins = Math.max(0, Math.floor((Date.now() - created) / 60_000));
  if (mins < 1) return 'just now';
  if (mins < 60) return `${mins}m ago`;
  const hrs = Math.floor(mins / 60);
  if (hrs < 24) return `${hrs}h ago`;
  return `${Math.floor(hrs / 24)}d ago`;
}

const ENTRANCE_EASING = Easing.bezier(0.22, 1, 0.36, 1);
const PULSE_EASING = Easing.bezier(0.4, 0, 0.2, 1);

// The dashboard shows a PREVIEW of the kitchen queue; the Active tab owns the
// full list. Kept small deliberately — the dashboard's job is a 2-second glance.
const IN_PROGRESS_PREVIEW = 5;

const IN_FLIGHT_STATUSES = new Set<Order['status']>([
  'accepted',
  'preparing',
  'ready',
]);

// A chef glancing for 2s with wet hands needs to register pending count,
// kitchen status, and any "ready" order. Past-tense numbers (earnings,
// rating) come last. See agent design notes — pending wins the top.
export default function DashboardScreen() {
  const { showAlert } = useAlert();
  const { t } = useTranslation();

  // Review + docs-deadline standing. Shares the root layout's cache entry, so
  // this is usually a cache read; the banner below is the chef's main surface
  // for "you're under review" and the 30-day documents countdown.
  const onboardingQ = useQuery({
    queryKey: ['chef', 'onboarding', 'status'],
    queryFn: () =>
      api.get<{
        status: string;
        docsComplete?: boolean;
        docsDaysLeft?: number;
      }>('/chef/onboarding/status'),
    staleTime: 60_000,
  });
  const onboardingInfo = onboardingQ.data?.data;
  const underReview =
    onboardingInfo?.status === 'pending_review' ||
    onboardingInfo?.status === 'submitted';
  const docsMissing = underReview && onboardingInfo?.docsComplete === false;
  const market = useKitchenMarket();
  const docsBannerBodyKey =
    market && market.code !== 'IN' ? 'onboarding.docsBannerBodyFoodReg' : 'onboarding.docsBannerBody';

  const user = useAuthStore((s) => s.user);
  const kitchen = useKitchen((s) => s.selected?.id);
  const checkPayout = usesPlatformPayouts(market?.code);
  const payoutQ = useQuery({
    enabled: checkPayout,
    queryKey: ['chef', 'payout', 'readiness', user?.id, kitchen ?? 'own'],
    queryFn: () => api.get<{ methodOnFile: boolean }>('/chef/payout/readiness'),
    staleTime: 60_000,
  });
  const payoutMissing = checkPayout && payoutQ.data?.data?.methodOnFile === false;
  const payoutBannerPrefix =
    market?.payoutRail === 'stripe' ? 'onboarding.payoutBannerStripe' : 'onboarding.payoutBanner';
  const isAuthenticated = useAuthStore((s) => s.isAuthenticated);
  const dockClearance = useDockClearance();
  const {
    data: dashboard,
    isLoading,
    refetch,
    isError,
    error,
  } = useVendorDashboard();
  const totalEarnings = formatMoney(Math.round(dashboard?.totalEarnings ?? 0), market?.currency);

  // Notification bell — unread badge + live socket so a new order or meal-plan
  // request lights the hero bell instantly. Gated on auth: previously mounted
  // unconditionally, 401-storming before sign-in completed (#869).
  const { data: unreadCount = 0 } = useUnreadCount(api, {
    enabled: isAuthenticated,
  });
  useNotificationSocket({
    api,
    apiBaseUrl: process.env.EXPO_PUBLIC_API_URL,
    getToken: () => useAuthStore.getState().accessToken,
  });

  const { data: pendingResp, refetch: refetchPending } =
    useVendorPendingOrders();
  const updateStatus = useUpdateOrderStatus();
  const toggleMutation = useToggleAcceptingOrders();
  const pauseMutation = usePauseReceiving();
  const resumeMutation = useResumeReceiving();
  const { triggerAction, isLoading: orderActionLoading } = useOrderAction();
  const { data: expiringDocsData } = useExpiringDocuments();
  const { data: fssaiData } = useFssaiRequest();
  const { data: actionRequests } = useActionRequiredAdminRequests();
  const { data: mealPlanResp, refetch: refetchMealPlans } =
    useChefMealPlanRequests();
  // Cancellation requests awaiting the chef's confirm (#475). These are
  // time-boxed — the customer is waiting and an unanswered request auto-resolves
  // against the chef — so they belong in ACTION REQUIRED, not only behind
  // More → Cancellations where the chef had to go looking for them.
  const { data: cancelResp, refetch: refetchCancellations } =
    useCancellationRequests('pending_vendor');
  const pendingCancellations = cancelResp?.data ?? [];

  // User-initiated pull-to-refresh only — avoids the stuck-spinner bug when
  // React Query's isRefetching fires for background refetches (focus, mutation
  // invalidation, stale-time expiry).
  const [isPulling, setIsPulling] = useState(false);
  async function onPullRefresh(): Promise<void> {
    setIsPulling(true);
    try {
      await Promise.all([
        refetch(),
        refetchPending(),
        refetchMealPlans(),
        refetchCancellations(),
      ]);
    } finally {
      setIsPulling(false);
    }
  }

  const expiringDocs = expiringDocsData?.documents ?? [];
  // Every live transition of a filing request earns a line here, the same way an
  // order does — the chef should not have to open a menu to learn where it is.
  const fssaiNotice = fssaiDashboardNotice(fssaiData?.request ?? null);
  const fssaiRequest = fssaiData?.request ?? null;
  // Keyed by request AND status, so clearing one update does not silence the
  // next. An urgent card is not dismissible — hiding "we need your photo ID"
  // would leave the chef with a request that never moves and no way to know why.
  const fssaiNoticeKey =
    fssaiRequest && fssaiNotice?.tone === 'calm'
      ? `fssai:${fssaiRequest.id}:${fssaiRequest.status}`
      : null;
  const { dismissed: fssaiDismissed, dismiss: dismissFssai } =
    useDismissedNotice(fssaiNoticeKey);
  const showFssaiNotice = !!fssaiNotice && !(fssaiNoticeKey && fssaiDismissed);
  const pendingMealPlans = mealPlanResp?.data ?? [];

  const displayName = deriveDisplayName(
    user as { name?: string; email?: string } | null,
  );

  const pendingOrders = pendingResp?.orders ?? [];
  // #695: read the server's kitchen queue. It is scoped by status and ordered
  // oldest-first, so a rush can't evict the order being cooked — which is what
  // filtering the 10-row `recentOrders` window used to do, leaving live food with
  // no ticket anywhere in the app.
  //
  // The fallback keeps an app that outran the API deploy working (with the old
  // window's limits) rather than showing an empty kitchen.
  const inFlightOrders = useMemo(() => {
    if (dashboard?.activeOrders) return dashboard.activeOrders;
    return (dashboard?.recentOrders ?? []).filter((o) =>
      IN_FLIGHT_STATUSES.has(o.status as Order['status']),
    );
  }, [dashboard?.activeOrders, dashboard?.recentOrders]);

  const week = useMemo(
    () =>
      weekSummary({
        revenue: dashboard?.weekRevenue ?? 0,
        currency: market?.currency,
        settledOrders: dashboard?.weekSettledOrders,
        orders: dashboard?.weekOrders ?? 0,
      }),
    [dashboard?.weekRevenue, dashboard?.weekSettledOrders, dashboard?.weekOrders, market?.currency],
  );

  // Last order timestamp across pending + recent. Drives the dead-screen
  // reassurance copy: a chef staring at an empty screen at 3am needs to
  // know it's quiet, not that the platform broke.
  const lastOrderIso = useMemo(() => {
    const all: string[] = [
      ...pendingOrders.map((o) => o.createdAt),
      ...(dashboard?.recentOrders ?? []).map((o) => o.createdAt),
    ];
    if (all.length === 0) return null;
    return all.reduce((a, b) =>
      new Date(a).getTime() > new Date(b).getTime() ? a : b,
    );
  }, [pendingOrders, dashboard?.recentOrders]);

  // 404 with "Chef profile not found" → user signed in but never
  // completed onboarding. Auto-route to the wizard. Preserved from v2.
  useEffect(() => {
    if (!isError) return;
    const status = (error as { response?: { data?: { error?: string } } } | null)
      ?.response?.data?.error;
    if (status === 'Chef profile not found') {
      router.replace('/(onboarding)/personal-info');
    }
  }, [isError, error]);

  // Live pulse on the Open pill's dot — a quiet "we're live" heartbeat.
  // 900 ms state-change easing, suspended under reduced motion. Must run
  // before the isError early return (hooks rule).
  const acceptingOrders = dashboard?.acceptingOrders ?? false;
  const reduceMotion = useReducedMotion();
  const pulse = useSharedValue(1);
  useEffect(() => {
    if (acceptingOrders && !reduceMotion) {
      pulse.value = withRepeat(
        withTiming(0.35, { duration: 900, easing: PULSE_EASING }),
        -1,
        true,
      );
    } else {
      cancelAnimation(pulse);
      pulse.value = 1;
    }
  }, [acceptingOrders, reduceMotion, pulse]);
  const pulseStyle = useAnimatedStyle(() => ({ opacity: pulse.value }));

  // Timed-pause state: closed AND a future reopen time → show "Back HH:MM".
  const pausedUntil = dashboard?.pausedUntil
    ? new Date(dashboard.pausedUntil)
    : null;
  const isPaused =
    !acceptingOrders &&
    pausedUntil !== null &&
    !Number.isNaN(pausedUntil.getTime()) &&
    pausedUntil.getTime() > Date.now();
  const statusBusy =
    toggleMutation.isPending ||
    pauseMutation.isPending ||
    resumeMutation.isPending ||
    isLoading;
  const statusLabel = acceptingOrders
    ? 'Open'
    : isPaused
      ? `Back ${pausedUntil!.toLocaleTimeString('en-IN', { hour: 'numeric', minute: '2-digit' })}`
      : 'Closed';

  // Tapping the status pill opens Open / Close / Pause {15,30,60} as a native
  // sheet (iOS) or chained alert (Android) — the same pattern orders.tsx uses.
  function openStatusMenu(): void {
    const options: { label: string; action: () => void }[] = acceptingOrders
      ? [
          { label: 'Close kitchen', action: () => toggleMutation.mutate(false) },
          { label: 'Pause 15 min', action: () => pauseMutation.mutate(15) },
          { label: 'Pause 30 min', action: () => pauseMutation.mutate(30) },
          { label: 'Pause 60 min', action: () => pauseMutation.mutate(60) },
        ]
      : [{ label: 'Open kitchen', action: () => resumeMutation.mutate() }];

    if (Platform.OS === 'ios') {
      ActionSheetIOS.showActionSheetWithOptions(
        {
          title: 'Kitchen status',
          options: [...options.map((o) => o.label), 'Cancel'],
          cancelButtonIndex: options.length,
        },
        (i) => {
          if (i < options.length) options[i]!.action();
        },
      );
    } else {
      showAlert('Kitchen status', undefined, [
        ...options.map((o) => ({ text: o.label, onPress: o.action })),
        { text: 'Cancel', style: 'cancel' as const },
      ]);
    }
  }

  // Meals due in the next 24h — plan days included, not just live orders.
  // MUST stay above the isError early return (hooks rule): this hook was added
  // below it (#831), so the render after ANY dashboard-query error — including
  // the 401s every screen gets once an account is deleted — had one hook fewer
  // than the render before it. React throws "Rendered fewer hooks than
  // expected" and the error boundary swallowed the whole app.
  const { data: upcomingData } = useChefUpcoming(24);
  const upcomingMeals = upcomingData?.meals ?? [];

  if (isError) {
    return (
      <SafeAreaView style={styles.errorScreen}>
        <Text style={styles.errorTitle}>{t('dashboard.errorTitle')}</Text>
        <Text style={styles.errorBody}>
          {t('dashboard.errorBody')}
        </Text>
        <Pressable
          onPress={() => refetch()}
          style={styles.errorPrimary}
          accessibilityRole="button"
          accessibilityLabel={t('common.retry')}
          android_ripple={{ color: `${theme.colors.paper}33`, borderless: false }}
        >
          <Text style={styles.errorPrimaryText}>{t('common.retry')}</Text>
        </Pressable>
        <Pressable
          onPress={() => router.replace('/(onboarding)/personal-info')}
          style={styles.errorSecondary}
          accessibilityRole="button"
          accessibilityLabel={t('dashboard.completeOnboarding')}
          android_ripple={{ color: `${theme.colors.ink.DEFAULT}14`, borderless: false }}
        >
          <Text style={styles.errorSecondaryText}>{t('dashboard.completeOnboarding')}</Text>
        </Pressable>
      </SafeAreaView>
    );
  }

  // Which non-à-la-carte sources are among the pending orders (#435) — lets the
  // persistent reminder distinguish plan/subscription/group arrivals, not just a
  // raw count. Deduped, order preserved by first appearance.
  const pendingSourceLabels = Array.from(
    new Set(
      pendingOrders.map((o) => orderSourceLabel(o.source)).filter((l): l is string => !!l),
    ),
  );
  const hasAlerts =
    pendingCancellations.length > 0 ||
    pendingMealPlans.length > 0 ||
    (actionRequests?.length ?? 0) > 0 ||
    expiringDocs.length > 0 ||
    fssaiNotice?.tone === 'urgent';

  // Nothing to act on → fill the empty space with the status prompt instead of a
  // blank screen. Broadened from the old 120-min "quiet" rule: a closed or idle
  // kitchen should always show where it stands (the copy already points at the
  // Closed pill to reopen). Any pending / in-flight order or alert pre-empts it.
  const isQuiet =
    !isLoading &&
    pendingOrders.length === 0 &&
    inFlightOrders.length === 0 &&
    !hasAlerts;

  // Today card visibility — hidden when the chef has truly zero history
  // (new install): `₹0 | 0 orders | 0.0★` reads as a broken screen.
  const showToday =
    !isLoading &&
    ((dashboard?.totalOrders ?? 0) > 0 || (dashboard?.totalReviews ?? 0) > 0);

  // Dark hero banner (reinstated): greeting + status pill + today's numbers
  // folded into one ink card — the single statement piece; everything below is
  // calm white-on-bone. R1: a chef with zero reviews sees a "New" chip instead
  // of a misleading "0.0★".
  const hasReviews = (dashboard?.totalReviews ?? 0) > 0;

  // Audience line — hidden at zero rather than showing "0 · 0", which reads as
  // a failure the chef can do nothing about on a kitchen nobody has found yet.
  const likeCount = dashboard?.likeCount ?? 0;
  const subscriberCount = dashboard?.subscriberCount ?? 0;
  const showAudience = !isLoading && (likeCount > 0 || subscriberCount > 0);

  return (
    <SafeAreaView style={styles.root} edges={['top', 'left', 'right']}>
      <ScrollView
        contentContainerStyle={[
          styles.scrollContent,
          { paddingBottom: dockClearance },
        ]}
        refreshControl={
          <RefreshControl
            refreshing={isPulling}
            onRefresh={onPullRefresh}
            tintColor={theme.colors.ink.DEFAULT}
          />
        }
      >
        {/* Review standing — the chef's main surface for "you're under
            review" and the 30-day documents countdown. Amber = act now
            (documents missing); bone = calm status (docs in, awaiting admin). */}
        {docsMissing ? (
          <Pressable
            style={styles.reviewBannerUrgent}
            onPress={() => router.push('/(onboarding)/documents')}
            accessibilityRole="button"
          >
            <Text style={styles.reviewBannerTitle}>
              {t('onboarding.docsBannerTitle', {
                days: onboardingInfo?.docsDaysLeft ?? 30,
              })}
            </Text>
            <Text style={styles.reviewBannerBody}>{t(docsBannerBodyKey)}</Text>
            <Text style={styles.reviewBannerCta}>{t('onboarding.docsBannerCta')} →</Text>
          </Pressable>
        ) : underReview ? (
          <Pressable
            style={styles.reviewBannerCalm}
            onPress={() => router.push('/(onboarding)/pending')}
            accessibilityRole="button"
          >
            <Text style={styles.reviewBannerTitle}>{t('onboarding.reviewBannerTitle')}</Text>
            <Text style={styles.reviewBannerBody}>{t('onboarding.reviewBannerBody')}</Text>
          </Pressable>
        ) : null}

        {payoutMissing ? (
          <Pressable
            style={styles.reviewBannerUrgent}
            onPress={() => router.push('/payout')}
            accessibilityRole="button"
          >
            <Text style={styles.reviewBannerTitle}>{t('onboarding.payoutBannerTitle')}</Text>
            <Text style={styles.reviewBannerBody}>{t(`${payoutBannerPrefix}Body`)}</Text>
            <Text style={styles.reviewBannerCta}>{t(`${payoutBannerPrefix}Cta`)} →</Text>
          </Pressable>
        ) : null}

        {/* Zone A — Dark hero banner (UI-V2 §4, reinstated). Greeting + name,
            the Open/Closed status pill, and today's numbers folded into one ink
            card — the single statement piece; everything below is calm
            white-on-bone. Open pill = green fill + paper text; Closed =
            transparent + ink.soft border + mist text. Stats sit under a hairline
            in light numerals: earnings prominent, orders + rating beside it. */}
        <Animated.View
          style={styles.hero}
          entering={
            reduceMotion
              ? undefined
              : FadeInDown.duration(250).easing(ENTRANCE_EASING)
          }
        >
          <View style={styles.heroTopRow}>
            <View style={styles.heroGreetingBlock}>
              <Text style={styles.heroGreeting}>{t(deriveGreetingKey())}</Text>
              <Text style={styles.heroName} numberOfLines={1}>
                {displayName}
              </Text>
            </View>
            <Pressable
              onPress={() => router.push('/notifications')}
              accessibilityRole="button"
              accessibilityLabel={
                unreadCount > 0 ? `Notifications, ${unreadCount} unread` : 'Notifications'
              }
              hitSlop={8}
              android_ripple={{ color: `${theme.colors.paper}22`, borderless: true, radius: 22 }}
              style={styles.heroBellBtn}
            >
              <Bell size={22} color={theme.colors.paper} />
              {unreadCount > 0 ? (
                <View style={styles.heroBellBadge}>
                  <Text style={styles.heroBellBadgeText}>
                    {unreadCount > 9 ? '9+' : unreadCount}
                  </Text>
                </View>
              ) : null}
            </Pressable>
            <Pressable
              onPress={openStatusMenu}
              disabled={statusBusy}
              accessibilityRole="button"
              accessibilityLabel={
                acceptingOrders
                  ? t('dashboard.kitchenAccessibilityOpen')
                  : isPaused
                    ? t('dashboard.kitchenAccessibilityPaused', {
                        time: statusLabel.replace('Back ', ''),
                      })
                    : t('dashboard.kitchenAccessibilityClosed')
              }
              hitSlop={8}
              android_ripple={{
                color: acceptingOrders
                  ? `${theme.colors.paper}33`
                  : `${theme.colors.paper}14`,
                borderless: false,
              }}
            >
              {({ pressed }) => (
                // Visual layer on an inner View — iOS occasionally drops
                // backgroundColor + borderWidth from a Pressable with a
                // function-style `style` prop.
                <View
                  style={[
                    styles.statusPill,
                    acceptingOrders
                      ? styles.statusPillOpen
                      : styles.statusPillClosed,
                    pressed && { opacity: 0.85 },
                    statusBusy && { opacity: 0.5 },
                  ]}
                >
                  <Animated.View
                    style={[
                      styles.statusDot,
                      {
                        backgroundColor: acceptingOrders
                          ? theme.colors.paper
                          : theme.colors.ink.muted,
                      },
                      acceptingOrders && pulseStyle,
                    ]}
                  />
                  <Text
                    style={[
                      styles.statusPillLabel,
                      {
                        color: acceptingOrders
                          ? theme.colors.paper
                          : theme.colors.mist.DEFAULT,
                      },
                    ]}
                  >
                    {statusLabel}
                  </Text>
                </View>
              )}
            </Pressable>
          </View>
          {/* Each stat is a doorway to the screen that explains it: Earnings →
              payouts, Orders → today's list, Rating → reviews. */}
          {showToday && (
            <View style={styles.heroStatsRow}>
              <Pressable
                onPress={() => router.push('/earnings')}
                accessibilityRole="button"
                accessibilityLabel={`Total earnings: ${totalEarnings}. Tap to see payouts and transactions.`}
                hitSlop={8}
                style={styles.heroStatMain}
              >
                {/* Scales rather than truncating: a lakh-plus earner would
                    otherwise read "1,23,4…" now the row carries four stats. */}
                <Text
                  style={styles.heroEarnings}
                  numberOfLines={1}
                  adjustsFontSizeToFit
                  minimumFontScale={0.7}
                >
                  {totalEarnings}
                </Text>
                <Text style={styles.heroStatLabel} numberOfLines={1}>
                  {t('dashboard.totalEarnings')}
                </Text>
              </Pressable>
              <Pressable
                onPress={() => router.push('/(tabs)/orders')}
                accessibilityRole="button"
                accessibilityLabel={`${dashboard?.totalOrders ?? 0} orders in total. Tap to see them.`}
                hitSlop={8}
                style={styles.heroStatCol}
              >
                <Text style={styles.heroStatValue}>{dashboard?.totalOrders ?? 0}</Text>
                <Text style={styles.heroStatLabel} numberOfLines={1}>
                  {t('dashboard.totalOrders')}
                </Text>
              </Pressable>
              <Pressable
                onPress={() => router.push('/reviews')}
                accessibilityRole="button"
                accessibilityLabel={
                  hasReviews
                    ? `Rating: ${(dashboard?.rating ?? 0).toFixed(1)} out of 5. Tap to read your reviews.`
                    : 'No reviews yet. Tap to read your reviews.'
                }
                hitSlop={8}
                style={styles.heroStatCol}
              >
                {hasReviews ? (
                  <Text style={styles.heroStatValue}>
                    {(dashboard?.rating ?? 0).toFixed(1)}★
                  </Text>
                ) : (
                  <View style={styles.heroNewChip}>
                    <Text style={styles.heroNewChipText}>
                      {t('dashboard.ratingNew')}
                    </Text>
                  </View>
                )}
                <Text style={styles.heroStatLabel} numberOfLines={1}>
                  {t('dashboard.rating')}
                </Text>
              </Pressable>
              {/* The audience is a headline number like the rest, so it sits in
                  the same row rather than on a strip of its own. */}
              {showAudience && (
                <Pressable
                  onPress={() => router.push('/promote')}
                  accessibilityRole="button"
                  accessibilityLabel={`${likeCount} likes and ${subscriberCount} subscribers. Tap to promote your kitchen.`}
                  hitSlop={8}
                  style={styles.heroStatCol}
                >
                  {/* Icons rather than words: no "1 likes" plural to translate,
                      and a people glyph for subscribers so it can't be read as
                      the notification bell above it. */}
                  <View style={styles.audienceCounts}>
                    <Heart size={13} color={theme.colors.mist.DEFAULT} strokeWidth={2} />
                    <Text style={styles.audienceValue}>{likeCount}</Text>
                    <Users size={13} color={theme.colors.mist.DEFAULT} strokeWidth={2} />
                    <Text style={[styles.audienceValue, styles.audienceValueLast]}>
                      {subscriberCount}
                    </Text>
                  </View>
                  <Text style={styles.heroStatLabel} numberOfLines={1}>
                    {t('dashboard.audience')}
                  </Text>
                </Pressable>
              )}
            </View>
          )}
        </Animated.View>

        {/* This-week snapshot — one quiet line of trend context beyond today's
            numbers, only when there's a week to show. */}
        {week && (
          <View style={styles.weekRow}>
            <Text style={styles.weekLabel}>{t('dashboard.thisWeek')}</Text>
            <Text style={styles.weekValue} numberOfLines={1}>
              {t(week.key, week.params)}
            </Text>
          </View>
        )}

        {/* Under the hero, not above it: the greeting and today's numbers are
            what a chef opens the app for, and a filing update is context on top
            of that rather than something to read first. */}
        {showFssaiNotice && fssaiNotice ? (
          <Pressable
            style={[
              styles.fssaiCard,
              fssaiNotice.tone === 'urgent' && styles.fssaiCardUrgent,
            ]}
            onPress={() => router.push('/fssai')}
            accessibilityRole="button"
            accessibilityLabel={`${fssaiNotice.title}. ${fssaiNotice.body}`}
          >
            <View style={styles.fssaiCardText}>
              <Text style={styles.fssaiCardTitle}>{fssaiNotice.title}</Text>
              <Text style={styles.fssaiCardBody}>{fssaiNotice.body}</Text>
            </View>
            {fssaiNoticeKey ? (
              <Pressable
                onPress={dismissFssai}
                accessibilityRole="button"
                accessibilityLabel="Clear this update"
                hitSlop={12}
                style={styles.fssaiCardClear}
              >
                <Text style={styles.fssaiCardClearText}>✕</Text>
              </Pressable>
            ) : (
              <Text style={styles.fssaiCardChevron}>›</Text>
            )}
          </Pressable>
        ) : null}

        {/* Sandbox banner. While an admin has this kitchen in a test session,
            every figure on this screen belongs to the sandbox — a chef must
            never read those as real earnings. Sits above everything, including
            the FSSAI lockout, because it changes what all of it MEANS. */}
        {dashboard?.mode === 'test' && (
          <View style={styles.testModeBanner}>
            <Text style={styles.testModeBannerTitle}>TEST MODE</Text>
            <Text style={styles.testModeBannerBody}>
              The Fe3dr team is running tests on your kitchen to investigate an
              issue. Orders and earnings shown here are not real, and customers
              cannot order from you right now. Your real orders and menu are
              safe and return as soon as testing finishes.
            </Text>
            {dashboard.testSessionNo ? (
              <Text style={styles.testModeBannerMeta}>
                Reference: test session {dashboard.testSessionNo}
              </Text>
            ) : null}
          </View>
        )}

        {/* FSSAI lockout (#92): a lapsed food-safety licence pauses the
            kitchen entirely (orders blocked + payouts frozen server-side).
            Headline banner above the action stack — the chef must grasp
            "you're offline" before anything else. Driven by the authoritative
            server-computed `fssaiLocked` flag. */}
        {dashboard?.fssaiLocked && (
          <Animated.View
            style={styles.alertSection}
            entering={
              reduceMotion
                ? undefined
                : FadeInDown.delay(40).duration(250).easing(ENTRANCE_EASING)
            }
          >
            <View style={styles.alertCards}>
              <Pressable
                onPress={() => router.push('/documents/renew')}
                accessibilityRole="button"
                accessibilityLabel={t('dashboard.fssaiLockedTitle')}
                android_ripple={{ color: `${theme.colors.ink.DEFAULT}14`, borderless: false }}
              >
                {({ pressed }) => (
                  <View
                    style={[
                      styles.alertCard,
                      styles.alertCardSevere,
                      pressed && { opacity: 0.85 },
                    ]}
                  >
                    <View style={styles.alertRowTop}>
                      <View
                        style={[
                          styles.alertDot,
                          { backgroundColor: theme.colors.destructive.DEFAULT },
                        ]}
                      />
                      <Text style={styles.alertLabel} numberOfLines={2}>
                        {t('dashboard.fssaiLockedTitle')}
                      </Text>
                      <Text style={styles.alertCta}>
                        {t('dashboard.renewLicence')}
                      </Text>
                    </View>
                    <Text style={styles.alertBody}>
                      {t('dashboard.fssaiLockedBody')}
                    </Text>
                  </View>
                )}
              </Pressable>
            </View>
          </Animated.View>
        )}

        {/* Zone B' — single merged ACTION REQUIRED stack (UI-V2 spec §7).
            Admin requests first (an admin explicitly asked the chef for
            something — fresher / higher-friction), then doc expiry (a
            lapsed FSSAI license hides the kitchen from customers). */}
        {hasAlerts && (
          <Animated.View
            style={styles.alertSection}
            entering={
              reduceMotion
                ? undefined
                : FadeInDown.delay(60).duration(250).easing(ENTRANCE_EASING)
            }
          >
            <Text style={styles.sectionLabel}>{t('dashboard.actionRequired')}</Text>
            <View style={styles.alertCards}>
              {/* Cancellation requests lead the stack: a customer is actively
                  waiting, the window is time-boxed (vendorRespondBy), and not
                  answering resolves it against the chef. Everything below is
                  less urgent. */}
              {pendingCancellations.length > 0 && (
                <Pressable
                  onPress={() => router.push('/cancel-requests')}
                  accessibilityRole="button"
                  accessibilityLabel={
                    pendingCancellations.length === 1
                      ? 'A customer asked to cancel an order. Tap to review and confirm.'
                      : `${pendingCancellations.length} customers asked to cancel orders. Tap to review.`
                  }
                  android_ripple={{ color: `${theme.colors.ink.DEFAULT}14`, borderless: false }}
                >
                  {({ pressed }) => (
                    <View
                      style={[
                        styles.alertCard,
                        pressed && { opacity: 0.85 },
                      ]}
                    >
                      <View style={styles.alertRowTop}>
                        <View
                          style={[
                            styles.alertDot,
                            { backgroundColor: theme.colors.destructive.DEFAULT },
                          ]}
                        />
                        <Text style={styles.alertLabel} numberOfLines={1}>
                          {pendingCancellations.length === 1
                            ? 'Cancellation request'
                            : `${pendingCancellations.length} cancellation requests`}
                        </Text>
                        <Text style={styles.alertCta}>Review</Text>
                      </View>
                      <Text style={styles.alertBody} numberOfLines={1}>
                        {pendingCancellations.length === 1
                          ? 'A customer wants to cancel — confirm to set the refund.'
                          : 'Customers are waiting on your confirmation.'}
                      </Text>
                    </View>
                  )}
                </Pressable>
              )}
              {pendingMealPlans.length > 0 && (
                <Pressable
                  onPress={() =>
                    pendingMealPlans.length === 1
                      ? router.push(`/meal-plans/${pendingMealPlans[0]!.id}`)
                      : router.push('/meal-plans')
                  }
                  accessibilityRole="button"
                  accessibilityLabel={
                    pendingMealPlans.length === 1
                      ? `Meal plan request from ${mealPlanCustomerName(
                          pendingMealPlans[0]!,
                        )}. Tap to review and confirm the days.`
                      : `${pendingMealPlans.length} meal plan requests awaiting your confirmation. Tap to review.`
                  }
                  android_ripple={{ color: `${theme.colors.ink.DEFAULT}14`, borderless: false }}
                >
                  {({ pressed }) => (
                    <View
                      style={[
                        styles.alertCard,
                        pressed && { opacity: 0.85 },
                      ]}
                    >
                      <View style={styles.alertRowTop}>
                        <View
                          style={[
                            styles.alertDot,
                            { backgroundColor: theme.colors.ink.DEFAULT },
                          ]}
                        />
                        <Text style={styles.alertLabel} numberOfLines={1}>
                          {pendingMealPlans.length === 1
                            ? t('dashboard.mealPlanRequestOne')
                            : t('dashboard.mealPlanRequestMany', {
                                count: pendingMealPlans.length,
                              })}
                        </Text>
                        <Text style={styles.alertCta}>
                          {t('dashboard.mealPlanReview')}
                        </Text>
                      </View>
                      <Text style={styles.alertBody} numberOfLines={1}>
                        {pendingMealPlans.length === 1
                          ? t('dashboard.mealPlanBodyOne', {
                              name: mealPlanCustomerName(pendingMealPlans[0]!),
                              count: pendingMealPlans[0]!.days.length,
                            })
                          : t('dashboard.mealPlanBodyMany')}
                      </Text>
                    </View>
                  )}
                </Pressable>
              )}
              {(actionRequests ?? []).map((req) => (
                <Pressable
                  key={req.id}
                  onPress={() => router.push('/admin-requests')}
                  accessibilityRole="button"
                  accessibilityLabel={`Admin needs information for ${req.title}. Tap to view.`}
                  android_ripple={{ color: `${theme.colors.ink.DEFAULT}14`, borderless: false }}
                >
                  {({ pressed }) => (
                    <View
                      style={[
                        styles.alertCard,
                        pressed && { opacity: 0.85 },
                      ]}
                    >
                      <View style={styles.alertRowTop}>
                        <View
                          style={[
                            styles.alertDot,
                            { backgroundColor: theme.colors.amber.DEFAULT },
                          ]}
                        />
                        <Text style={styles.alertLabel} numberOfLines={1}>
                          {t('dashboard.adminNeedsInfo')}
                        </Text>
                        <Text style={styles.alertCta}>{t('dashboard.viewRequest')}</Text>
                      </View>
                      <Text style={styles.alertBody} numberOfLines={1}>
                        {req.title}
                      </Text>
                    </View>
                  )}
                </Pressable>
              ))}
              {expiringDocs.map((doc) => {
                // Severity by urgency: red ≤7d / expired, amber 8–30d, grey
                // >30d. Stripe + dot share this so they never disagree.
                const accent =
                  doc.daysUntilExpiry <= 7
                    ? theme.colors.destructive.DEFAULT
                    : doc.daysUntilExpiry <= 30
                      ? theme.colors.amber.DEFAULT
                      : theme.colors.ink.muted;
                // Route to the standalone re-upload screen (it has a back
                // button) — NOT the onboarding wizard step, which traps a live
                // chef with no way back.
                return (
                <Pressable
                  key={doc.id}
                  onPress={() => router.push('/documents/renew')}
                  accessibilityRole="button"
                  accessibilityLabel={`${describeDocumentType(doc.type)} expires in ${doc.daysUntilExpiry} days. Tap to re-upload.`}
                  android_ripple={{ color: `${theme.colors.ink.DEFAULT}14`, borderless: false }}
                >
                  {({ pressed }) => (
                    <View
                      style={[
                        styles.alertCard,
                        pressed && { opacity: 0.85 },
                      ]}
                    >
                      <View style={styles.alertRowTop}>
                        <View
                          style={[styles.alertDot, { backgroundColor: accent }]}
                        />
                        <Text style={styles.alertLabel} numberOfLines={1}>
                          {doc.daysUntilExpiry <= 0
                            ? t('dashboard.expired')
                            : doc.daysUntilExpiry === 1
                              ? t('dashboard.expiresInDay', {
                                  count: doc.daysUntilExpiry,
                                })
                              : t('dashboard.expiresInDays', {
                                  count: doc.daysUntilExpiry,
                                })}
                        </Text>
                        <Text style={styles.alertCta}>{t('dashboard.reupload')}</Text>
                      </View>
                      <Text style={styles.alertBody} numberOfLines={1}>
                        {t('dashboard.docExpiresOn', {
                          document: describeDocumentType(doc.type),
                          date: new Date(doc.expiryDate).toLocaleDateString(
                            'en-IN',
                            {
                              day: 'numeric',
                              month: 'short',
                              year: 'numeric',
                            },
                          ),
                        })}
                      </Text>
                    </View>
                  )}
                </Pressable>
                );
              })}
            </View>
          </Animated.View>
        )}

        {/* Zone B — Action queue. The hero when there's anything to act on.
            White shadowed cards on the bone canvas — each row demands a
            decision. */}
        {isLoading ? (
          <View style={styles.actionList}>
            <Skeleton
              height={120}
              style={{ borderRadius: theme.radius.DEFAULT }}
            />
            <Skeleton
              height={120}
              style={{
                borderRadius: theme.radius.DEFAULT,
                marginTop: theme.spacing[2],
              }}
            />
          </View>
        ) : pendingOrders.length > 0 ? (
          <View>
            {/* Persistent new-order reminder (#435) — shows for ANY pending
                count (not just a surge), covers all order sources (à-la-carte +
                plan-day + subscription + group), and names the special sources
                present so the chef can tell a plan/group arrival apart. Tapping
                opens the full orders tab. The count-increase haptic fires in
                useVendorPendingOrders. */}
            <Pressable
              onPress={() => router.push('/(tabs)/orders')}
              accessibilityRole="button"
              accessibilityLabel={t('dashboard.ordersAwaiting', { count: pendingOrders.length })}
              style={styles.surgeBanner}
              android_ripple={{ color: `${theme.colors.ink.DEFAULT}14`, borderless: false }}
            >
              <View
                style={[
                  styles.statusDot,
                  { backgroundColor: theme.colors.amber.DEFAULT },
                ]}
              />
              <View style={{ flex: 1 }}>
                <Text style={styles.surgeBannerLabel}>
                  {t('dashboard.ordersAwaiting', { count: pendingOrders.length })}
                </Text>
                {pendingSourceLabels.length > 0 && (
                  <Text style={styles.surgeBannerSub} numberOfLines={1}>
                    {pendingSourceLabels.join(' · ')}
                  </Text>
                )}
              </View>
            </Pressable>
            <View style={styles.actionList}>
              {pendingOrders.slice(0, 3).map((order) => (
                <PendingOrderCard
                  key={order.id}
                  order={order}
                  disabled={orderActionLoading}
                  onOpenDetail={() => router.push(`/orders/${order.id}`)}
                />
              ))}
              {pendingOrders.length > 3 && (
                <Pressable
                  onPress={() => router.push('/(tabs)/orders')}
                  hitSlop={6}
                  style={styles.seeMoreInline}
                  accessibilityRole="link"
                  accessibilityLabel={t('dashboard.seeMore', { count: pendingOrders.length - 3 })}
                  android_ripple={{ color: `${theme.colors.ink.DEFAULT}14`, borderless: false }}
                >
                  <Text style={styles.seeMoreInlineLabel}>
                    {t('dashboard.seeMore', { count: pendingOrders.length - 3 })}
                  </Text>
                </Pressable>
              )}
            </View>
          </View>
        ) : null}

        {/* Zone C — In progress. Full-detail stepper cards so the chef sees
            each order's lifecycle at a glance and can advance with one tap.
            Visual demotion vs pending is intentional: pending = hero cards
            (act now), in-progress = informational stepper cards (just be
            aware + optionally advance). */}
        {!isLoading && inFlightOrders.length > 0 && (
          <Animated.View
            style={styles.section}
            entering={
              reduceMotion
                ? undefined
                : FadeInDown.delay(140).duration(250).easing(ENTRANCE_EASING)
            }
          >
            <Text style={styles.sectionLabel}>{t('dashboard.inProgress')}</Text>
            <View style={styles.inProgressList}>
              {inFlightOrders.slice(0, IN_PROGRESS_PREVIEW).map((order) => (
                <ActiveOrderCard
                  key={order.id}
                  order={order as ActiveOrderCardOrder}
                  isPending={
                    updateStatus.isPending &&
                    updateStatus.variables?.orderId === order.id
                  }
                  onAdvance={(orderId, nextStatus) =>
                    updateStatus.mutate({ orderId, status: nextStatus })
                  }
                  onOpenDetail={(orderId) =>
                    router.push(`/orders/${orderId}`)
                  }
                />
              ))}
              {/* The list was hard-capped at 5 with NO overflow affordance, while
                  the pending section above has one — so orders 6+ were silently
                  truncated with nowhere to go. Now the dashboard is an explicit
                  preview and the Active tab holds the full queue (#695). */}
              {inFlightOrders.length > IN_PROGRESS_PREVIEW && (
                <Pressable
                  onPress={() => router.push('/(tabs)/orders')}
                  hitSlop={6}
                  style={styles.seeMoreInline}
                  accessibilityRole="link"
                  accessibilityLabel={`See all ${inFlightOrders.length} orders in progress`}
                  android_ripple={{ color: `${theme.colors.ink.DEFAULT}14`, borderless: false }}
                >
                  <Text style={styles.seeMoreInlineLabel}>
                    {t('dashboard.seeMore', {
                      count: inFlightOrders.length - IN_PROGRESS_PREVIEW,
                    })}
                  </Text>
                </Pressable>
              )}
            </View>
          </Animated.View>
        )}

        {/* What the kitchen owes in the next 24 hours, order or not.
            The dashboard read only live orders, so a pre-booked tiffin day was
            invisible until its order locked 12h before service — a chef with a
            confirmed week still saw "Quiet right now". This renders above that
            reassurance so committed meals are never hidden behind it. */}
        {upcomingMeals.length > 0 && (
          <View style={styles.upcomingSection}>
            <Text style={styles.sectionLabel}>Next 24 hours</Text>
            {upcomingMeals.map((m) => (
              <Pressable
                key={m.dayId}
                onPress={() => router.push(`/meal-plans/${m.planId}`)}
                disabled={!m.planId}
                style={styles.upcomingRow}
                accessibilityRole="button"
                accessibilityLabel={`${m.dishName || 'Meal'}, ${m.slot} at ${upcomingClock(
                  m.startsAt,
                )} for ${m.customerName}. Open plan ${m.planNumber}.`}
                android_ripple={{ color: `${theme.colors.ink}11`, borderless: false }}
              >
                {/* Children-as-function, not style-as-function: the interop
                    runtime drops styles from the latter (#976). */}
                {({ pressed }) => (
                  <View style={[styles.upcomingInner, pressed && styles.upcomingRowPressed]}>
                    <View style={styles.upcomingMain}>
                      <Text style={styles.upcomingDish} numberOfLines={1}>
                        {m.dishName || 'Meal'}
                      </Text>
                      <Text style={styles.upcomingMeta} numberOfLines={1}>
                        {m.slot} · {upcomingClock(m.startsAt)} · {m.customerName}
                      </Text>
                    </View>
                    <Text style={styles.upcomingWhen}>
                      {m.status === 'prepared' ? 'Prepared' : upcomingCountdown(m.startsAt)}
                    </Text>
                  </View>
                )}
              </Pressable>
            ))}
          </View>
        )}

        {/* Today's numbers now live in the dark hero banner above (Zone A). */}

        {/* Quiet state — dead-screen reassurance pushed to the visible
            bottom of the viewport via marginTop:auto on the contentContainer's
            flexGrow:1. A chef staring at an empty screen at 3am needs to
            know it's quiet, not that the platform broke. The "TODAY" stat
            card bottom-anchors here too (UI-V2 spec §7) — it only lives in
            the hero-adjacent inline slot above when there's active content. */}
        {isQuiet && (
          <View style={styles.bottomZone}>
            <View style={styles.quietBlock}>
              <Text style={styles.quietHeadline}>
                {acceptingOrders
                  ? t('dashboard.quietRightNow')
                  : t('dashboard.kitchenClosed')}
              </Text>
              <Text style={styles.quietBody}>
                {acceptingOrders
                  ? lastOrderIso
                    ? t('dashboard.quietLastOrder', {
                        ago: formatMinutesAgo(lastOrderIso),
                      })
                    : t(underReview ? 'dashboard.quietOpenUnderReview' : 'dashboard.quietOpen')
                  : t('dashboard.quietClosed')}
              </Text>
            </View>
          </View>
        )}
      </ScrollView>
    </SafeAreaView>
  );
}

/** "in 3h" / "in 40m" — a chef reads time-to-cook, not a clock face. */
function upcomingCountdown(iso: string): string {
  const mins = Math.round((new Date(iso).getTime() - Date.now()) / 60000);
  if (mins <= 0) return 'now';
  if (mins < 60) return `in ${mins}m`;
  const h = Math.floor(mins / 60);
  return h < 24 ? `in ${h}h` : `in ${Math.floor(h / 24)}d`;
}

function upcomingClock(iso: string): string {
  return new Date(iso).toLocaleTimeString('en-IN', { hour: 'numeric', minute: '2-digit' });
}

const styles = StyleSheet.create({
  root: { flex: 1, backgroundColor: theme.colors.bone },
  scrollContent: {
    flexGrow: 1,
    paddingHorizontal: theme.spacing[4],
    paddingBottom: theme.spacing[6],
  },
  bottomZone: {
    marginTop: 'auto',
    gap: theme.spacing[4],
  },
  upcomingSection: { marginTop: 24 },
  upcomingRow: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 12,
    paddingVertical: 12,
    // 44px floor: this is a touch target now, not a label.
    minHeight: 44,
    borderBottomWidth: StyleSheet.hairlineWidth,
    borderBottomColor: theme.colors.mist.DEFAULT,
  },
  upcomingInner: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 12,
    flex: 1,
  },
  upcomingRowPressed: { opacity: 0.6 },
  upcomingMain: { flex: 1, minWidth: 0 },
  upcomingDish: { fontSize: 15, fontWeight: '600', color: theme.colors.ink.DEFAULT },
  upcomingMeta: { fontSize: 13, color: theme.colors.ink.soft, marginTop: 2, textTransform: 'capitalize' },
  upcomingWhen: { fontSize: 13, fontWeight: '600', color: theme.colors.ink.soft },
  sectionLabel: {
    fontFamily: 'Inter-SemiBold',
    fontSize: theme.typography.size.caption.size,
    letterSpacing: 1.4,
    color: theme.colors.ink.muted,
    marginBottom: theme.spacing[2],
  },

  // Zone A — Dark hero banner (reinstated): greeting + status + today's numbers
  // folded into one ink card. The single statement piece.
  reviewBannerUrgent: {
    backgroundColor: theme.colors.amber.tint,
    borderLeftWidth: 3,
    borderLeftColor: theme.colors.amber.DEFAULT,
    borderRadius: theme.radius.md,
    paddingHorizontal: theme.spacing[4],
    paddingVertical: theme.spacing[3],
    marginBottom: theme.spacing[3],
  },
  reviewBannerCalm: {
    backgroundColor: theme.colors.bone,
    borderRadius: theme.radius.md,
    paddingHorizontal: theme.spacing[4],
    paddingVertical: theme.spacing[3],
    marginBottom: theme.spacing[3],
  },
  reviewBannerTitle: {
    fontFamily: 'Inter-SemiBold',
    fontSize: theme.typography.size.bodySm.size,
    color: theme.colors.ink.DEFAULT,
    marginBottom: 2,
  },
  reviewBannerBody: {
    fontFamily: 'Inter',
    fontSize: theme.typography.size.label.size,
    lineHeight: theme.typography.size.label.size * 1.45,
    color: theme.colors.ink.soft,
  },
  reviewBannerCta: {
    fontFamily: 'Inter-SemiBold',
    fontSize: theme.typography.size.label.size,
    color: theme.colors.ink.DEFAULT,
    marginTop: theme.spacing[2],
  },

  hero: {
    backgroundColor: theme.colors.ink.DEFAULT,
    borderRadius: theme.radius.lg,
    padding: theme.spacing[5],
    marginTop: theme.spacing[3],
    marginBottom: theme.spacing[6],
    gap: theme.spacing[5],
    ...theme.shadow[2],
  },
  heroTopRow: {
    flexDirection: 'row',
    alignItems: 'center',
    justifyContent: 'space-between',
    gap: theme.spacing[2],
  },
  heroGreetingBlock: {
    flex: 1,
  },
  heroBellBtn: {
    width: 40,
    height: 40,
    alignItems: 'center',
    justifyContent: 'center',
  },
  heroBellBadge: {
    position: 'absolute',
    top: 2,
    right: 2,
    minWidth: 16,
    height: 16,
    borderRadius: 8,
    paddingHorizontal: 3,
    alignItems: 'center',
    justifyContent: 'center',
    backgroundColor: theme.colors.success.DEFAULT,
    borderWidth: 1.5,
    borderColor: theme.colors.ink.DEFAULT,
  },
  heroBellBadgeText: {
    fontFamily: 'Inter-SemiBold',
    fontSize: 10,
    lineHeight: 12,
    color: theme.colors.paper,
    fontVariant: ['tabular-nums'],
  },
  heroGreeting: {
    fontFamily: 'Inter',
    fontSize: theme.typography.size.caption.size,
    letterSpacing: 0.2,
    color: theme.colors.ink.muted,
    marginBottom: theme.spacing[0.5],
  },
  heroName: {
    fontFamily: 'Geist-Bold',
    fontSize: 24,
    color: theme.colors.paper,
    letterSpacing: -0.3,
  },
  // Stats under a hairline: earnings takes the remaining width (flex), orders +
  // rating sit compact beside it; alignItems flex-end lands all three labels on
  // one baseline despite the taller earnings figure.
  heroStatsRow: {
    flexDirection: 'row',
    alignItems: 'flex-end',
    gap: theme.spacing[4],
    borderTopWidth: StyleSheet.hairlineWidth,
    borderTopColor: theme.colors.ink.soft,
    paddingTop: theme.spacing[4],
  },
  heroStatMain: {
    flex: 1,
  },
  heroStatCol: {
    alignItems: 'flex-start',
  },
  heroEarnings: {
    fontFamily: 'Geist-Bold',
    fontSize: 30,
    lineHeight: 34,
    letterSpacing: -0.5,
    color: theme.colors.paper,
    fontVariant: ['tabular-nums'],
  },
  heroStatValue: {
    fontFamily: 'Inter-SemiBold',
    fontSize: 16,
    lineHeight: 22,
    color: theme.colors.paper,
    fontVariant: ['tabular-nums'],
  },
  heroStatLabel: {
    fontFamily: 'Inter',
    fontSize: theme.typography.size.caption.size,
    letterSpacing: 0.2,
    color: theme.colors.ink.muted,
    marginTop: theme.spacing[1],
  },
  // R1 rating zero-state chip on the dark banner — light chip, not a broken "0.0★".
  heroNewChip: {
    backgroundColor: theme.colors.ink.soft,
    borderRadius: theme.radius.full,
    paddingHorizontal: theme.spacing[2],
    paddingVertical: 3,
  },
  heroNewChipText: {
    fontFamily: 'Inter-SemiBold',
    fontSize: theme.typography.size.caption.size,
    color: theme.colors.paper,
  },
  // This-week snapshot — a quiet caption row under the hero. Pulled up close to
  // the banner (negative top) so it reads as part of the header, not a section.
  fssaiCard: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: theme.spacing[3],
    marginHorizontal: theme.spacing[4],
    marginTop: theme.spacing[3],
    padding: theme.spacing[4],
    borderRadius: theme.radius.lg,
    backgroundColor: theme.colors.paper,
    borderWidth: StyleSheet.hairlineWidth,
    borderColor: theme.colors.mist.DEFAULT,
  },
  fssaiCardUrgent: {
    backgroundColor: theme.colors.amber.tint,
    borderColor: theme.colors.amber.DEFAULT,
  },
  fssaiCardText: { flex: 1, gap: 2 },
  fssaiCardTitle: {
    fontFamily: 'Inter-SemiBold',
    fontSize: theme.typography.size.bodySm.size,
    color: theme.colors.ink.DEFAULT,
  },
  fssaiCardBody: {
    fontFamily: 'Inter',
    fontSize: theme.typography.size.caption.size,
    lineHeight: 18,
    color: theme.colors.ink.soft,
  },
  fssaiCardChevron: { fontSize: 22, color: theme.colors.ink.soft },
  fssaiCardClear: { paddingHorizontal: theme.spacing[1] },
  fssaiCardClearText: { fontSize: 16, color: theme.colors.ink.muted },

  weekRow: {
    flexDirection: 'row',
    alignItems: 'center',
    justifyContent: 'space-between',
    marginTop: -theme.spacing[4],
    marginBottom: theme.spacing[6],
    paddingHorizontal: theme.spacing[1],
  },
  audienceCounts: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: theme.spacing[1],
  },
  // Same type as weekValue, without its left margin — the row's gap spaces
  // these, so each pair reads as one icon-and-number unit.
  // Same type as the stat values above, so the banner reads as one column of
  // numbers; the row's own gap spaces each icon-and-number pair.
  audienceValue: {
    fontFamily: 'Inter-SemiBold',
    fontSize: 16,
    lineHeight: 22,
    color: theme.colors.paper,
    fontVariant: ['tabular-nums'],
    marginRight: theme.spacing[2],
  },
  audienceValueLast: { marginRight: 0 },
  weekLabel: {
    fontFamily: 'Inter-SemiBold',
    fontSize: theme.typography.size.caption.size,
    letterSpacing: 0.6,
    color: theme.colors.ink.muted,
  },
  weekValue: {
    fontFamily: 'Inter-SemiBold',
    fontSize: theme.typography.size.bodySm.size,
    color: theme.colors.ink.DEFAULT,
    fontVariant: ['tabular-nums'],
    flexShrink: 1,
    textAlign: 'right',
    marginLeft: theme.spacing[3],
  },
  // Open/Closed status pill on the dark banner. Open = green fill + paper text
  // (green is the operational-positive exception); Closed = transparent +
  // ink.soft border + mist text.
  statusPill: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 6,
    paddingHorizontal: theme.spacing[4],
    paddingVertical: theme.spacing[2],
    borderRadius: theme.radius.full,
    minHeight: 40,
    minWidth: 92,
    justifyContent: 'center',
  },
  statusPillOpen: {
    backgroundColor: theme.colors.success.DEFAULT,
  },
  statusPillClosed: {
    backgroundColor: 'transparent',
    borderWidth: 1,
    borderColor: theme.colors.ink.soft,
  },
  statusDot: {
    width: 8,
    height: 8,
    borderRadius: 4,
  },
  statusPillLabel: {
    fontFamily: 'Inter-SemiBold',
    fontSize: theme.typography.size.label.size,
    letterSpacing: 0.2,
  },

  // "TODAY" stat card (UI-V2 spec §7) — white card, 3 columns.
  todaySection: {
    marginTop: theme.spacing[6],
  },
  todayCard: {
    flexDirection: 'row',
    backgroundColor: theme.colors.paper,
    borderRadius: theme.radius.lg,
    paddingVertical: theme.spacing[4],
    paddingHorizontal: theme.spacing[3],
    ...theme.shadow[1],
  },
  // Plain flex:1 View — the equal-thirds distribution lives here, not on the
  // Pressable (which ignored flexGrow and collapsed to content width). minWidth:0
  // lets a long label ("Today's earnings") shrink instead of forcing the column
  // wider than its third.
  todayCol: {
    flexGrow: 1,
    flexShrink: 1,
    flexBasis: 0,
    minWidth: 0,
  },
  // The tap surface fills its column (alignSelf stretch) so the ripple covers the
  // full third and the value/label center within it.
  todayColTap: {
    alignSelf: 'stretch',
    alignItems: 'center',
    paddingVertical: theme.spacing[1],
  },
  // Fixed-height value slot so every stat's label sits on the same line. The
  // earnings value is 24px and orders/rating are 16px — without a common slot
  // height the taller earnings pushed its label down, leaving the three labels
  // (Today's earnings / Orders / Rating) at three different heights.
  todayValueSlot: {
    height: 32,
    justifyContent: 'center',
    alignItems: 'center',
  },
  // Touch feedback for the stat tiles. Opacity only — the design system animates
  // opacity/transform and nothing else.
  todayColPressed: {
    opacity: 0.6,
  },
  todayDivider: {
    width: StyleSheet.hairlineWidth,
    backgroundColor: theme.colors.mist.DEFAULT,
    marginVertical: theme.spacing[1],
  },
  todayEarnings: {
    fontFamily: 'Geist-Bold',
    fontSize: 24,
    lineHeight: 28,
    letterSpacing: -0.3,
    color: theme.colors.ink.DEFAULT,
    fontVariant: ['tabular-nums'],
  },
  todayValue: {
    fontFamily: 'Inter-SemiBold',
    fontSize: 16,
    lineHeight: 22,
    color: theme.colors.ink.DEFAULT,
    fontVariant: ['tabular-nums'],
  },
  todayLabel: {
    fontFamily: 'Inter',
    fontSize: theme.typography.size.caption.size,
    letterSpacing: 0.2,
    color: theme.colors.ink.muted,
    marginTop: theme.spacing[1],
  },
  // R1 rating zero-state chip — vendor: mist bg + ink.soft text.
  newChip: {
    backgroundColor: theme.colors.mist.DEFAULT,
    borderRadius: theme.radius.full,
    paddingHorizontal: theme.spacing[2],
    paddingVertical: 3,
  },
  newChipText: {
    fontFamily: 'Inter-SemiBold',
    fontSize: theme.typography.size.caption.size,
    color: theme.colors.ink.soft,
  },

  // Zone B' — merged ACTION REQUIRED alert stack
  alertSection: {
    marginBottom: theme.spacing[6],
  },
  testModeBanner: {
    backgroundColor: '#FDE68A',
    borderRadius: 8,
    paddingHorizontal: 12,
    paddingVertical: 10,
    marginBottom: 12,
  },
  testModeBannerTitle: {
    fontFamily: 'Inter-SemiBold',
    fontSize: 12,
    letterSpacing: 0.6,
    color: '#78350F',
  },
  testModeBannerBody: {
    fontFamily: 'Inter-Regular',
    fontSize: 13,
    lineHeight: 18,
    color: '#78350F',
    marginTop: 2,
  },
  testModeBannerMeta: {
    fontFamily: 'Inter-SemiBold',
    fontSize: 11,
    color: '#92400E',
    marginTop: 6,
  },
  alertCards: {
    gap: theme.spacing[2],
  },
  // Compact alert card (UI-V2 spec §7): amber.tint bg, radius.md. Severity
  // is carried by the leading dot's colour, not the card chrome.
  alertCard: {
    backgroundColor: theme.colors.amber.tint,
    borderRadius: theme.radius.md,
    paddingHorizontal: theme.spacing[3],
    paddingVertical: theme.spacing[2],
    gap: theme.spacing[1],
  },
  // FSSAI lockout banner — a blocking condition (kitchen offline to
  // customers), one severity level above routine action items, so it gets
  // the destructive tint instead of the shared amber.tint default.
  alertCardSevere: {
    backgroundColor: theme.colors.destructive.tint,
  },
  alertRowTop: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: theme.spacing[2],
  },
  alertDot: {
    width: 6,
    height: 6,
    borderRadius: 3,
  },
  alertLabel: {
    flex: 1,
    fontFamily: 'Inter-SemiBold',
    fontSize: theme.typography.size.label.size,
    color: theme.colors.ink.DEFAULT,
    letterSpacing: 0.1,
  },
  alertCta: {
    fontFamily: 'Inter-SemiBold',
    fontSize: theme.typography.size.bodySm.size,
    color: theme.colors.ink.DEFAULT,
    letterSpacing: 0.1,
  },
  alertBody: {
    fontFamily: 'Inter',
    fontSize: theme.typography.size.bodySm.size,
    color: theme.colors.ink.soft,
    lineHeight: 19,
  },

  // Zone B — Action queue + surge banner + see-more link
  surgeBanner: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: theme.spacing[2],
    paddingHorizontal: theme.spacing[3],
    paddingVertical: theme.spacing[2],
    borderRadius: theme.radius.md,
    backgroundColor: theme.colors.amber.tint,
    marginBottom: theme.spacing[3],
  },
  surgeBannerLabel: {
    fontFamily: 'Inter-SemiBold',
    fontSize: theme.typography.size.bodySm.size,
    color: theme.colors.ink.DEFAULT,
    letterSpacing: 0.1,
  },
  surgeBannerSub: {
    fontFamily: 'Inter-Medium',
    fontSize: theme.typography.size.caption.size,
    color: theme.colors.ink.soft,
    marginTop: 2,
  },
  actionList: { gap: theme.spacing[2] },
  seeMoreInline: {
    alignSelf: 'flex-start',
    paddingVertical: theme.spacing[2],
    marginTop: theme.spacing[1],
  },
  seeMoreInlineLabel: {
    fontFamily: 'Inter-SemiBold',
    fontSize: theme.typography.size.bodySm.size,
    color: theme.colors.ink.DEFAULT,
  },

  // Zone C — In progress stepper cards
  section: {
    marginTop: theme.spacing[6],
  },
  inProgressList: {
    gap: theme.spacing[2],
  },

  // Dead-screen reassurance — bottom-anchored via parent bottomZone
  quietBlock: {
    paddingBottom: theme.spacing[6],
  },
  quietHeadline: {
    fontFamily: 'Geist-Bold',
    fontSize: theme.typography.size.h2.size,
    color: theme.colors.ink.DEFAULT,
    letterSpacing: -0.2,
    marginBottom: theme.spacing[2],
  },
  quietBody: {
    fontFamily: 'Inter',
    fontSize: theme.typography.size.bodySm.size,
    color: theme.colors.ink.soft,
    lineHeight: 20,
    maxWidth: 320,
  },

  // Error state — preserved from v2, canvas bg per UI-V2 spec
  errorScreen: {
    flex: 1,
    alignItems: 'center',
    justifyContent: 'center',
    paddingHorizontal: theme.spacing[6],
    backgroundColor: theme.colors.bone,
  },
  errorTitle: {
    fontFamily: 'Geist-Bold',
    fontSize: theme.typography.size.h2.size,
    color: theme.colors.ink.DEFAULT,
    textAlign: 'center',
    marginBottom: theme.spacing[2],
  },
  errorBody: {
    fontFamily: 'Inter',
    fontSize: theme.typography.size.body.size,
    color: theme.colors.ink.muted,
    textAlign: 'center',
    marginBottom: theme.spacing[6],
  },
  errorPrimary: {
    backgroundColor: theme.colors.ink.DEFAULT,
    borderRadius: theme.radius.md,
    paddingHorizontal: theme.spacing[6],
    paddingVertical: theme.spacing[3],
  },
  errorPrimaryText: {
    color: theme.colors.paper,
    fontFamily: 'Inter-SemiBold',
    fontSize: theme.typography.size.body.size,
  },
  errorSecondary: {
    marginTop: theme.spacing[3],
    borderRadius: theme.radius.md,
    paddingHorizontal: theme.spacing[6],
    paddingVertical: theme.spacing[3],
  },
  errorSecondaryText: {
    color: theme.colors.ink.DEFAULT,
    fontFamily: 'Inter-SemiBold',
    fontSize: theme.typography.size.body.size,
  },
});

