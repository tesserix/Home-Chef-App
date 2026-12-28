import React, { useMemo, useState } from 'react';
import {
  ActivityIndicator,
  FlatList,
  Platform,
  Pressable,
  RefreshControl,
  ScrollView,
  StyleSheet,
  Text,
  View,
} from 'react-native';
import { SafeAreaView } from 'react-native-safe-area-context';
import { useRouter } from 'expo-router';
import { AlertCircle, ShoppingBag, Receipt } from 'lucide-react-native';
import { customerColors } from '@homechef/mobile-shared/theme';
import { useDockClearance } from '../../components/navigation/Dock';
import { ScreenTitle } from '../../components/shared/ScreenTitle';
import { useAuthStore } from '../../store/auth-store';
import { useOrderHistory } from '../../hooks/useOrderHistory';
import { OrderCard } from '../../components/orders/OrderCard';
import type { Order } from '../../types/customer';
import { GuestGate } from '../../components/GuestGate';
import { useIsGuest } from '../../hooks/useRequireAccount';
import { HAIRLINE } from '../../lib/hairline';

// Android ripple tints — translucent tokens, never a new literal colour.
const CHIP_RIPPLE = `${customerColors.charcoal.DEFAULT}14`;
const CTA_RIPPLE = `${customerColors.canvas}33`;

// ─── Types ───────────────────────────────────────────────────────────────────

// A "Meal plans" segment used to sit here, switching this screen between orders
// and the meal-plan list. Removed: the same MealPlanList was reachable from the
// Plans dock tab, this segment, Profile → My meal plans and the /meal-plans
// route — four doors to one room. Orders is a BACKWARD-looking transaction
// history; a meal plan is a forward commitment with meals still to come, an
// approval that may still be owed and days still skippable. Filing it under
// Orders told the customer it was a past event. The Plans tab is one tab away
// and owns it now, and this screen is left with a single level of switching
// instead of two stacked ones that had to be colour-coded apart.

type StatusFilter = 'all' | 'active' | 'delivered' | 'cancelled';

const STATUS_FILTERS: { key: StatusFilter; label: string }[] = [
  { key: 'all', label: 'All' },
  { key: 'active', label: 'Active' },
  { key: 'delivered', label: 'Delivered' },
  { key: 'cancelled', label: 'Cancelled' },
];

// Maps filter key → API status param. 'active' covers multiple statuses;
// the backend handles it as a group filter. No business logic change.
const STATUS_MAP: Record<StatusFilter, string | undefined> = {
  all: undefined,
  active: 'active',
  delivered: 'delivered',
  cancelled: 'cancelled',
};

// ─── Loading skeleton — matches OrderCard proportions ────────────────────────

function SkeletonCard() {
  return (
    <View style={skeletonStyles.card}>
      <View style={skeletonStyles.topRow}>
        {/* Matches OrderCard's 48x48 chef-photo footprint so the swap from
            skeleton to real content never jumps the row height. */}
        <View style={skeletonStyles.avatar} />
        <View style={skeletonStyles.col}>
          <View style={[skeletonStyles.line, { width: '60%', height: 14 }]} />
          <View style={[skeletonStyles.line, { width: '35%', height: 11 }]} />
        </View>
        <View style={[skeletonStyles.chip, { width: 76, height: 24 }]} />
      </View>
      <View style={skeletonStyles.hairline} />
      <View style={skeletonStyles.bottomRow}>
        <View style={[skeletonStyles.line, { width: '50%', height: 12 }]} />
        <View style={[skeletonStyles.line, { width: '20%', height: 16 }]} />
      </View>
    </View>
  );
}

const skeletonStyles = StyleSheet.create({
  card: {
    marginHorizontal: 16,
    marginVertical: 5,
    borderRadius: 12,
    borderWidth: HAIRLINE,
    borderColor: customerColors.hairline,
    paddingHorizontal: 16,
    paddingVertical: 14,
    backgroundColor: customerColors.canvas,
  },
  topRow: {
    flexDirection: 'row',
    alignItems: 'center',
    justifyContent: 'space-between',
    gap: 10,
  },
  avatar: {
    width: 48,
    height: 48,
    borderRadius: 24,
    backgroundColor: customerColors.hairline,
  },
  col: { flex: 1, gap: 6 },
  line: {
    borderRadius: 4,
    backgroundColor: customerColors.hairline,
  },
  chip: {
    borderRadius: 9999,
    backgroundColor: customerColors.surface.soft,
  },
  hairline: {
    height: StyleSheet.hairlineWidth,
    backgroundColor: customerColors.hairline,
    marginVertical: 12,
  },
  bottomRow: {
    flexDirection: 'row',
    justifyContent: 'space-between',
    alignItems: 'center',
  },
});

// ─── Error state — mirrors favorites' ErrorState pattern (R8 triad) ───────────

function ErrorState({ onRetry }: { onRetry: () => void }) {
  return (
    <View style={emptyStyles.container}>
      <View style={emptyStyles.iconCircle}>
        <AlertCircle size={34} color={customerColors.charcoal.soft} />
      </View>
      <View style={emptyStyles.textGroup}>
        <Text style={emptyStyles.title}>Something went wrong</Text>
        <Text style={emptyStyles.body}>We could not load your orders. Please try again.</Text>
      </View>
      <Pressable
        onPress={onRetry}
        accessibilityRole="button"
        accessibilityLabel="Retry loading orders"
        android_ripple={{ color: CTA_RIPPLE, borderless: false }}
      >
        {({ pressed }) => (
          <View
            style={[
              emptyStyles.cta,
              pressed && Platform.OS === 'ios' && emptyStyles.ctaPressed,
            ]}
          >
            <Text style={emptyStyles.ctaLabel}>Try again</Text>
          </View>
        )}
      </Pressable>
    </View>
  );
}

// ─── Empty state — mirrors favorites empty state pattern exactly ──────────────

function EmptyState({ filter }: { filter: StatusFilter }) {
  const router = useRouter();

  const title =
    filter === 'all'
      ? 'No orders yet'
      : filter === 'active'
        ? 'No active orders'
        : filter === 'delivered'
          ? 'No delivered orders'
          : 'No cancelled orders';

  const body =
    filter === 'all'
      ? 'Browse home chefs and place your first order.'
      : 'Try switching to a different filter.';

  return (
    <View style={emptyStyles.container}>
      {/* Surface-soft icon circle — matches favorites empty state */}
      <View style={emptyStyles.iconCircle}>
        <ShoppingBag size={34} color={customerColors.charcoal.soft} />
      </View>
      <View style={emptyStyles.textGroup}>
        <Text style={emptyStyles.title}>{title}</Text>
        <Text style={emptyStyles.body}>{body}</Text>
      </View>
      {/* Coral "Browse chefs" CTA — visual styles on inner View per iOS bug */}
      {filter === 'all' && (
        <Pressable
          onPress={() => router.push('/(tabs)')}
          accessibilityRole="button"
          accessibilityLabel="Browse chefs"
          android_ripple={{ color: CTA_RIPPLE, borderless: false }}
        >
          {({ pressed }) => (
            <View
              style={[
                emptyStyles.cta,
                pressed && Platform.OS === 'ios' && emptyStyles.ctaPressed,
              ]}
            >
              <Text style={emptyStyles.ctaLabel}>Browse chefs</Text>
            </View>
          )}
        </Pressable>
      )}
    </View>
  );
}

const emptyStyles = StyleSheet.create({
  container: {
    flex: 1,
    alignItems: 'center',
    justifyContent: 'center',
    paddingHorizontal: 32,
    paddingTop: 64,
    gap: 16,
  },
  iconCircle: {
    width: 80,
    height: 80,
    borderRadius: 40,
    backgroundColor: customerColors.surface.soft,
    alignItems: 'center',
    justifyContent: 'center',
  },
  textGroup: {
    alignItems: 'center',
    gap: 8,
  },
  title: {
    fontFamily: 'Geist-Bold',
    fontSize: 20,
    color: customerColors.charcoal.DEFAULT,
    textAlign: 'center',
    letterSpacing: -0.2,
  },
  body: {
    fontFamily: 'Inter',
    fontSize: 14,
    color: customerColors.charcoal.soft,
    textAlign: 'center',
    lineHeight: 20,
  },
  cta: {
    // Primary coral button — radius 8, min-height 52, Inter-SemiBold
    backgroundColor: customerColors.coral.DEFAULT,
    borderRadius: 8,
    paddingHorizontal: 32,
    paddingVertical: 14,
    minHeight: 52,
    alignItems: 'center',
    justifyContent: 'center',
    marginTop: 8,
  },
  ctaLabel: {
    fontFamily: 'Inter-SemiBold',
    fontSize: 15,
    color: customerColors.canvas,
  },
  ctaPressed: {
    backgroundColor: customerColors.coral.pressed,
  },
});

// ─── Main screen ─────────────────────────────────────────────────────────────

export default function OrdersScreen() {
  // App Review 5.1.1(iv): this tab is account-based, so a guest gets an
  // explanation and a way in rather than an error or an empty list.
  //
  // The gate is a WRAPPER around a separate body component, not an early return
  // above the body's hooks. When auth flips while this tab is mounted (sign-out,
  // account deletion landing on guest Home), an early return would re-render
  // THIS component with a different hook count — "Rendered fewer hooks than
  // expected", the crash seen live on the vendor dashboard's identical pattern.
  // A wrapper just unmounts the body, which is always legal.
  const isGuest = useIsGuest();
  if (isGuest) {
    return (
      <GuestGate
        icon={Receipt}
        title="Your orders live here"
        body="Sign in to track deliveries, reorder favourites, and see every receipt."
      />
    );
  }
  return <OrdersScreenBody />;
}

function OrdersScreenBody() {
  const dockClearance = useDockClearance();
  const [activeFilter, setActiveFilter] = useState<StatusFilter>('all');
  const userId = useAuthStore((state) => state.user?.id);
  const {
    data, isPending, isError, isFetching, isRefetching, refetch,
    hasNextPage, fetchNextPage, isFetchingNextPage, isFetchNextPageError,
  } = useOrderHistory(userId, STATUS_MAP[activeFilter]);

  // Refetch publishes all pages together. Never clear visible rows while
  // waiting for the network, even when the response is structurally equal.
  const allOrders = useMemo(() => {
    const seen = new Set<string>();
    return data?.pages.flatMap(page => page.data.filter(order => {
      if (seen.has(order.id)) return false;
      seen.add(order.id);
      return true;
    })) ?? [];
  }, [data]);

  function handleRefresh() {
    void refetch({ cancelRefetch: isFetchingNextPage });
  }

  function handleLoadMore() {
    if (hasNextPage && !isFetching && !isError) {
      void fetchNextPage({ cancelRefetch: false });
    }
  }

  // ── Filter chip row — Airbnb charcoal-underline style from home screen ──
  // Selected = charcoal text + 2px charcoal bottom underline; unselected =
  // charcoal-soft, no fill, no border. Matches the cuisine category bar.
  const renderFilterBar = () => (
    <ScrollView
      horizontal
      showsHorizontalScrollIndicator={false}
      contentContainerStyle={styles.filterRowContent}
      style={styles.filterRow}
      accessibilityRole="tablist"
    >
      {STATUS_FILTERS.map((f) => {
        const isActive = activeFilter === f.key;
        return (
          <Pressable
            key={f.key}
            onPress={() => setActiveFilter(f.key)}
            accessibilityRole="tab"
            accessibilityState={{ selected: isActive }}
            accessibilityLabel={`Filter orders: ${f.label}`}
            android_ripple={{ color: CHIP_RIPPLE, borderless: false }}
          >
            {({ pressed }) => (
              <View
                style={[
                  styles.filterChip,
                  isActive && styles.filterChipActive,
                  pressed && Platform.OS === 'ios' && styles.filterChipPressed,
                ]}
              >
                <Text
                  style={[
                    styles.filterChipLabel,
                    isActive ? styles.filterChipLabelActive : styles.filterChipLabelDefault,
                  ]}
                >
                  {f.label}
                </Text>
              </View>
            )}
          </Pressable>
        );
      })}
    </ScrollView>
  );

  // ── Loading skeleton (first page only) ──
  if (isPending) {
    return (
      <SafeAreaView style={styles.root} edges={['top', 'left', 'right']}>
        <ScreenTitle title="Orders" />
        {/* Filter bar skeleton */}
        {renderFilterBar()}
        {/* Skeleton cards */}
        <View style={{ paddingTop: 8 }}>
          <SkeletonCard />
          <SkeletonCard />
          <SkeletonCard />
          <SkeletonCard />
        </View>
      </SafeAreaView>
    );
  }

  // ── Error + retry (R8 triad) — first page failed and nothing cached to show. ──
  if (isError && allOrders.length === 0) {
    return (
      <SafeAreaView style={styles.root} edges={['top', 'left', 'right']}>
        <ScreenTitle title="Orders" />
        {renderFilterBar()}
        <ErrorState onRetry={handleRefresh} />
      </SafeAreaView>
    );
  }

  return (
    <SafeAreaView style={styles.root} edges={['top', 'left', 'right']}>
      <ScreenTitle title="Orders" />

      {/* ── Airbnb-style filter chip row ── */}
      {renderFilterBar()}

      {isError && !isFetchNextPageError && (
        <Pressable accessibilityRole="button" accessibilityLabel="Retry refreshing orders" onPress={handleRefresh} style={styles.retry}>
          <Text style={emptyStyles.body}>Couldn’t refresh orders. Tap to retry.</Text>
        </Pressable>
      )}

      {/* ── Order list ── */}
      <FlatList<Order>
        style={styles.list}
        data={allOrders}
        keyExtractor={(item) => item.id}
        renderItem={({ item }) => <OrderCard order={item} />}
        refreshControl={
          <RefreshControl
            refreshing={isRefetching}
            onRefresh={handleRefresh}
            tintColor={customerColors.coral.DEFAULT}
          />
        }
        onEndReached={handleLoadMore}
        onEndReachedThreshold={0.3}
        contentContainerStyle={
          allOrders.length === 0
            ? styles.emptyContent
            : [styles.listContent, { paddingBottom: dockClearance }]
        }
        ListEmptyComponent={<EmptyState filter={activeFilter} />}
        ListFooterComponent={
          isFetchNextPageError ? (
            <Pressable
              accessibilityRole="button"
              accessibilityLabel="Retry loading more orders"
              onPress={() => void fetchNextPage({ cancelRefetch: false })}
              style={styles.retry}
            >
              <Text style={emptyStyles.body}>Couldn’t load more orders. Tap to retry.</Text>
            </Pressable>
          ) : isFetchingNextPage ? (
            <ActivityIndicator
              size="small"
              color={customerColors.coral.DEFAULT}
              style={styles.footerLoader}
            />
          ) : undefined
        }
      />
    </SafeAreaView>
  );
}

const styles = StyleSheet.create({
  root: {
    flex: 1,
    backgroundColor: customerColors.canvas,
  },


  // ── Geist-Bold "Orders" header — matches favorites pattern (px-4, pt-3, pb-2)
  // ── Airbnb category-bar style filter chips ──
  // No fill, no pill border. Selected = charcoal text + 2px charcoal underline.
  filterRow: {
    // No background; content sits on white canvas.
    //
    // flexGrow: 0 is load-bearing. React Native gives EVERY ScrollView a base
    // style of { flexGrow: 1, flexShrink: 1 } (ScrollView.js — baseHorizontal),
    // so a horizontal chip row is greedy by default. Next to the FlatList below
    // (flex: 1) the two flexGrow:1 siblings split the free space ~50/50: the
    // chips render at the top of a half-screen-tall row and leave a huge blank
    // gap above the list. Pinning it to 0 makes the row content-height and lets
    // the list take the rest.
    flexGrow: 0,
  },
  filterRowContent: {
    paddingHorizontal: 16,
    paddingBottom: 2,
    gap: 0,
  },
  filterChip: {
    paddingHorizontal: 14,
    paddingVertical: 8,
    minHeight: 44,
    justifyContent: 'center',
    // No background, no border — just text + optional underline
  },
  filterChipActive: {
    borderBottomWidth: 2,
    borderBottomColor: customerColors.charcoal.DEFAULT,
  },
  filterChipPressed: {
    opacity: 0.6,
  },
  filterChipLabel: {
    fontFamily: 'Inter',
    fontSize: 14,
  },
  filterChipLabelActive: {
    color: customerColors.charcoal.DEFAULT,
    fontFamily: 'Inter-SemiBold',
  },
  filterChipLabelDefault: {
    color: customerColors.charcoal.soft,
  },

  // ── List layout ──
  // flex:1 so the FlatList fills the viewport and scrolls. Without it the list
  // is content-sized: short filters (Active/Delivered) fit and look fine, but
  // long ones (All/Cancelled) overflow and can't scroll — so they truncate and
  // onEndReached never fires (no load-more).
  list: {
    flex: 1,
  },
  listContent: {
    paddingTop: 8,
    paddingBottom: 32,
  },
  emptyContent: {
    flexGrow: 1,
  },
  retry: {
    minHeight: 44,
    justifyContent: 'center',
    paddingHorizontal: 16,
  },
  footerLoader: {
    paddingVertical: 16,
  },
});
