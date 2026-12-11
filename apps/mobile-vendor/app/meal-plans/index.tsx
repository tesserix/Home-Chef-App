import {
  FlatList,
  Platform,
  Pressable,
  RefreshControl,
  StyleSheet,
  Text,
  View,
} from 'react-native';
import { SafeAreaView } from 'react-native-safe-area-context';
import { router } from 'expo-router';
import { CalendarDays, ChefHat, ChevronLeft, Inbox, RotateCcw, UtensilsCrossed } from 'lucide-react-native';
import { theme } from '@homechef/mobile-shared/theme';
import { Skeleton } from '@homechef/mobile-shared/ui';
import { useChefMealPlanRequests, useChefPendingRefundDecisions } from '../../hooks/useMealPlans';
import { MealPlanRequestCard } from '../../components/vendor/MealPlanRequestCard';

// Vendor tiffin hub (#195): pending meal-plan requests the chef must respond to
// (24h window), plus the entry point to edit the weekly menu the plans book from.
export default function MealPlansScreen() {
  const { data, isLoading, isError, refetch, isRefetching } = useChefMealPlanRequests();
  const requests = data?.data ?? [];
  // Plans already agreed but not yet fully cooked. Without this the kitchen had
  // no view of its own commitments: an accepted plan disappeared from every
  // chef-facing screen and only resurfaced as individual orders 12h before each
  // meal, so a week booked in advance was invisible to the chef who took it.
  const { data: upcomingData } = useChefMealPlanRequests('confirmed,active');
  const upcoming = upcomingData?.data ?? [];
  const { data: refundData } = useChefPendingRefundDecisions();
  const refundCount = refundData?.data?.length ?? 0;

  return (
    <SafeAreaView style={styles.root} edges={['top', 'left', 'right']}>
      <View style={styles.header}>
        <Pressable
          onPress={() => router.back()}
          hitSlop={8}
          accessibilityRole="button"
          accessibilityLabel="Go back"
          android_ripple={{ color: `${theme.colors.ink.DEFAULT}14`, borderless: true }}
        >
          {({ pressed }) => (
            <View style={pressed && Platform.OS === 'ios' && { opacity: 0.6 }}>
              <ChevronLeft size={24} color={theme.colors.ink.DEFAULT} />
            </View>
          )}
        </Pressable>
        <Text style={styles.title}>Tiffin plans</Text>
        <View style={{ width: 24 }} />
      </View>

      {/* Weekly-menu editor entry */}
      <Pressable
        onPress={() => router.push('/meal-plans/weekly-menu' as never)}
        accessibilityRole="button"
        accessibilityLabel="Weekly menu — set the dishes customers can pre-book, per day"
        android_ripple={{ color: `${theme.colors.ink.DEFAULT}14`, borderless: false }}
      >
        {({ pressed }) => (
          <View
            style={[
              styles.menuCta,
              pressed && Platform.OS === 'ios' && styles.pressed,
            ]}
          >
            <View style={styles.menuIcon}>
              <UtensilsCrossed
                size={20}
                color={theme.colors.ink.soft}
                strokeWidth={1.75}
              />
            </View>
            <View style={{ flex: 1 }}>
              <Text style={styles.menuCtaTitle}>Weekly menu</Text>
              <Text style={styles.menuCtaCaption}>
                Set the dishes customers can pre-book, per day
              </Text>
            </View>
            <CalendarDays size={18} color={theme.colors.ink.muted} />
          </View>
        )}
      </Pressable>

      {/* Per-date dynamic menu (#405/#406) — different dishes + a combo per day */}
      <Pressable
        onPress={() => router.push('/meal-plans/daily-menu' as never)}
        accessibilityRole="button"
        accessibilityLabel="Daily menu — different dishes each day, plus a combo or thali per day"
        android_ripple={{ color: `${theme.colors.ink.DEFAULT}14`, borderless: false }}
      >
        {({ pressed }) => (
          <View
            style={[
              styles.menuCta,
              pressed && Platform.OS === 'ios' && styles.pressed,
            ]}
          >
            <View style={styles.menuIcon}>
              <UtensilsCrossed
                size={20}
                color={theme.colors.ink.soft}
                strokeWidth={1.75}
              />
            </View>
            <View style={{ flex: 1 }}>
              <Text style={styles.menuCtaTitle}>Daily menu</Text>
              <Text style={styles.menuCtaCaption}>
                Different dishes each day + a combo/thali per day
              </Text>
            </View>
            <CalendarDays size={18} color={theme.colors.ink.muted} />
          </View>
        )}
      </Pressable>

      {/* Bulk prep view entry (#50) */}
      <Pressable
        onPress={() => router.push('/meal-plans/prep' as never)}
        accessibilityRole="button"
        accessibilityLabel="Tomorrow's prep — what you owe tomorrow, by dish, with a packing list"
        android_ripple={{ color: `${theme.colors.ink.DEFAULT}14`, borderless: false }}
      >
        {({ pressed }) => (
          <View
            style={[
              styles.menuCta,
              pressed && Platform.OS === 'ios' && styles.pressed,
            ]}
          >
            <View style={styles.menuIcon}>
              <ChefHat size={20} color={theme.colors.ink.soft} strokeWidth={1.75} />
            </View>
            <View style={{ flex: 1 }}>
              <Text style={styles.menuCtaTitle}>Tomorrow's prep</Text>
              <Text style={styles.menuCtaCaption}>
                What you owe tomorrow, by dish — with a packing list
              </Text>
            </View>
            <CalendarDays size={18} color={theme.colors.ink.muted} />
          </View>
        )}
      </Pressable>

      {/* Refund requests (v2) — late skips/cancels awaiting the chef's Full/Half/None/Decline */}
      <Pressable
        onPress={() => router.push('/meal-plans/refund-decisions' as never)}
        accessibilityRole="button"
        accessibilityLabel={`Refund requests${refundCount > 0 ? `, ${refundCount} awaiting your decision` : ''}`}
        android_ripple={{ color: `${theme.colors.ink.DEFAULT}14`, borderless: false }}
      >
        {({ pressed }) => (
          <View style={[styles.menuCta, pressed && Platform.OS === 'ios' && styles.pressed]}>
            <View style={styles.menuIcon}>
              <RotateCcw size={20} color={theme.colors.ink.soft} strokeWidth={1.75} />
            </View>
            <View style={{ flex: 1 }}>
              <Text style={styles.menuCtaTitle}>Refund requests</Text>
              <Text style={styles.menuCtaCaption}>
                Late skips/cancels — you decide how much to refund
              </Text>
            </View>
            {refundCount > 0 ? (
              <View style={styles.refundBadge}>
                <Text style={styles.refundBadgeText}>{refundCount > 9 ? '9+' : refundCount}</Text>
              </View>
            ) : (
              <CalendarDays size={18} color={theme.colors.ink.muted} />
            )}
          </View>
        )}
      </Pressable>

      <Text style={styles.sectionLabel}>Pending requests</Text>

      {isLoading ? (
        <View style={{ paddingHorizontal: theme.spacing[4], gap: theme.spacing[3] }}>
          <Skeleton style={styles.skeleton} />
          <Skeleton style={styles.skeleton} />
        </View>
      ) : isError ? (
        <View style={styles.empty}>
          <Text style={styles.emptyTitle}>Couldn't load requests</Text>
          <Text style={styles.emptyText}>Check your connection and try again.</Text>
          <Pressable
            onPress={() => refetch()}
            accessibilityRole="button"
            accessibilityLabel="Retry loading requests"
            android_ripple={{ color: `${theme.colors.paper}33`, borderless: false }}
          >
            {({ pressed }) => (
              <View
                style={[
                  styles.retryBtn,
                  pressed && Platform.OS === 'ios' && { opacity: 0.85 },
                ]}
              >
                <Text style={styles.retryLabel}>Retry</Text>
              </View>
            )}
          </Pressable>
        </View>
      ) : (
        <FlatList
          data={requests}
          keyExtractor={(p) => p.id}
          renderItem={({ item }) => (
            <MealPlanRequestCard
              plan={item}
              onPress={() => router.push(`/meal-plans/${item.id}` as never)}
            />
          )}
          contentContainerStyle={styles.listContent}
          refreshControl={
            <RefreshControl
              refreshing={isRefetching}
              onRefresh={() => { void refetch(); }}
              tintColor={theme.colors.ink.muted}
            />
          }
          ListEmptyComponent={
            <View style={styles.empty}>
              <Inbox size={40} color={theme.colors.ink.muted} strokeWidth={1.5} />
              <Text style={styles.emptyTitle}>No pending requests</Text>
              <Text style={styles.emptyText}>
                When a customer pre-books a plan, it appears here for you to
                accept or adjust.
              </Text>
            </View>
          }
          ListFooterComponent={
            <View>
              <Text style={styles.sectionLabel}>Upcoming plans</Text>
              {upcoming.length === 0 ? (
                <View style={styles.empty}>
                  <Text style={styles.emptyText}>
                    Plans you&apos;ve accepted stay here until every day is cooked.
                  </Text>
                </View>
              ) : (
                upcoming.map((p) => (
                  <MealPlanRequestCard
                    key={p.id}
                    plan={p}
                    onPress={() => router.push(`/meal-plans/${p.id}` as never)}
                  />
                ))
              )}
            </View>
          }
        />
      )}
    </SafeAreaView>
  );
}

const styles = StyleSheet.create({
  root: { flex: 1, backgroundColor: theme.colors.bone },
  header: {
    flexDirection: 'row',
    alignItems: 'center',
    justifyContent: 'space-between',
    paddingHorizontal: theme.spacing[4],
    paddingVertical: theme.spacing[3],
  },
  title: {
    fontFamily: 'Geist-Bold',
    fontSize: 20,
    color: theme.colors.ink.DEFAULT,
  },
  menuCta: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: theme.spacing[3],
    backgroundColor: theme.colors.paper,
    borderRadius: theme.radius.md,
    padding: theme.spacing[4],
    marginHorizontal: theme.spacing[4],
    marginBottom: theme.spacing[4],
    ...theme.shadow[1],
  },
  pressed: { backgroundColor: theme.colors.bone },
  menuIcon: {
    width: 36,
    height: 36,
    borderRadius: theme.radius.full,
    backgroundColor: theme.colors.bone,
    alignItems: 'center',
    justifyContent: 'center',
  },
  menuCtaTitle: {
    fontFamily: 'Inter-SemiBold',
    fontSize: 16,
    color: theme.colors.ink.DEFAULT,
  },
  refundBadge: {
    minWidth: 22,
    height: 22,
    borderRadius: 11,
    paddingHorizontal: 6,
    backgroundColor: theme.colors.ink.DEFAULT,
    alignItems: 'center',
    justifyContent: 'center',
  },
  refundBadgeText: {
    fontFamily: 'Inter-SemiBold',
    fontSize: 12,
    color: theme.colors.paper,
  },
  menuCtaCaption: {
    fontFamily: 'Inter',
    fontSize: 13,
    color: theme.colors.ink.muted,
    marginTop: 2,
  },
  sectionLabel: {
    fontFamily: 'Inter-SemiBold',
    fontSize: 13,
    letterSpacing: 0.3,
    textTransform: 'uppercase',
    color: theme.colors.ink.soft,
    paddingHorizontal: theme.spacing[4],
    marginBottom: theme.spacing[3],
  },
  listContent: { paddingBottom: theme.spacing[10] },
  skeleton: { height: 110, borderRadius: theme.radius.md },
  empty: {
    alignItems: 'center',
    paddingHorizontal: theme.spacing[8],
    paddingTop: theme.spacing[10],
    gap: theme.spacing[2],
  },
  emptyTitle: {
    fontFamily: 'Inter-SemiBold',
    fontSize: 16,
    color: theme.colors.ink.DEFAULT,
    marginTop: theme.spacing[2],
  },
  emptyText: {
    fontFamily: 'Inter',
    fontSize: 14,
    color: theme.colors.ink.muted,
    textAlign: 'center',
    lineHeight: 20,
    marginBottom: theme.spacing[4],
  },
  retryBtn: {
    backgroundColor: theme.colors.ink.DEFAULT,
    borderRadius: theme.radius.md,
    paddingHorizontal: theme.spacing[6],
    minHeight: 44,
    alignItems: 'center',
    justifyContent: 'center',
  },
  retryLabel: {
    fontFamily: 'Inter-SemiBold',
    fontSize: theme.typography.size.bodySm.size,
    color: theme.colors.paper,
  },
});
