import { formatMoney } from '../../lib/format';
import { Platform, Pressable, StyleSheet, Text, View } from 'react-native';
import Animated, {
  useReducedMotion,
  useSharedValue,
  withSequence,
  withTiming,
  useAnimatedStyle,
} from 'react-native-reanimated';
import { Image } from 'expo-image';
import { router } from 'expo-router';
import { Bookmark, Clock, UtensilsCrossed } from 'lucide-react-native';
import { customerColors } from '@homechef/mobile-shared/theme';
import { useFavorites, useToggleFavorite } from '../../hooks/useFavorites';
import { useRequireAccount } from '../../hooks/useRequireAccount';
import type { Chef } from '../../types/customer';
import { deliveryFeeLabel } from '../../lib/delivery-fee-label';

// Android ripple tints — translucent colours derived from existing tokens
// (never a new literal colour), matching the primitive Button's `withAlpha`
// convention: card body gets an ink tint, the heart (on a dark photo scrim)
// gets a white tint.
const CARD_RIPPLE = `${customerColors.charcoal.DEFAULT}14`;
const HEART_RIPPLE = `${customerColors.canvas}59`;

interface ChefCardProps {
  chef: Chef;
  compact?: boolean;
}

export function ChefCard({ chef, compact = false }: ChefCardProps) {
  const reduceMotion = useReducedMotion();

  // Derive favorited state from the favorites list by chefId.
  const { data: favoritesData } = useFavorites();
  const isFavorited =
    (favoritesData?.data ?? []).some((entry) => entry.chefId === chef.id) ??
    false;

  const toggleFavorite = useToggleFavorite();
  const requireAccount = useRequireAccount();

  // Heart scale-pop: 1 → 1.2 → 1 in 150ms, gated by useReducedMotion.
  const heartScale = useSharedValue(1);
  const heartAnimStyle = useAnimatedStyle(() => ({
    transform: [{ scale: heartScale.value }],
  }));

  function handleToggleFavorite() {
    // Favourites live server-side against a user id, so this is one of the
    // actions that genuinely needs an account (App Review 5.1.1(iv)).
    if (!requireAccount('save a chef')) return;
    if (!reduceMotion) {
      heartScale.value = withSequence(
        withTiming(1.25, { duration: 75 }),
        withTiming(1, { duration: 75 }),
      );
    }
    toggleFavorite.mutate({ chefId: chef.id, isFavorited });
  }

  function handlePress() {
    router.push(`/chef/${chef.id}`);
  }

  const hasImage = Boolean(chef.imageUrl);

  // The API serves a reduced payload — name and photo, nothing actionable, plus
  // this message — for a kitchen this customer may not order from: under
  // maintenance (#794), or in test mode with the customer off the allowlist
  // (#1163). Its detail route 404s, so the card must not be tappable at all.
  const unorderable = Boolean(chef.unavailableMessage);

  // Real-time availability presentation (server-computed). The dot + word reflect
  // the SAME gates the order path enforces (accepting + live schedule + daily
  // cutoff + platform hours), so an "Open" card can no longer be rejected at
  // checkout. Falls back to the boolean isOpen when the API omits availability.
  const av = chef.availability;
  const availStatus = av?.status;
  const isClosingSoon = availStatus === 'closing_soon';
  const isOpeningSoon = availStatus === 'opening_soon';
  const orderableNow = av ? av.orderable : chef.isOpen;
  const statusWord = av
    ? av.orderable
      ? 'Open'
      : isOpeningSoon
        ? 'Opening soon'
        : availStatus === 'paused'
          ? 'Paused'
          : 'Closed'
    : chef.isOpen
      ? 'Open'
      : 'Closed';
  // The Uber-Eats-style "soon" pill text (with the countdown) is the server label.
  const soonLabel = av && (isClosingSoon || isOpeningSoon) ? av.label : null;

  return (
    // Outer View: shadow lives here so it's not clipped.
    // iOS requires shadow + overflow on separate Views.
    <View style={styles.outerShadow}>
      {/* Inner clip: rounds corners + clips image without killing the shadow. */}
      <View style={styles.innerClip}>
        <Pressable
          onPress={handlePress}
          disabled={unorderable}
          accessibilityLabel={
            unorderable ? `${chef.name} — unavailable` : `View ${chef.name}`
          }
          accessibilityRole="button"
          accessibilityState={{ disabled: unorderable }}
          android_ripple={
            unorderable ? undefined : { color: CARD_RIPPLE, borderless: false }
          }
        >
          {({ pressed }) => (
            <View
              style={[
                styles.card,
                compact && styles.row,
                pressed && Platform.OS === 'ios' && styles.cardPressed,
                unorderable && styles.cardUnorderable,
              ]}
            >
              <View style={[styles.photoContainer, compact && styles.thumbnail]}>
                {hasImage ? (
                  <Image
                    source={{ uri: chef.imageUrl }}
                    style={styles.photo}
                    contentFit="cover"
                    placeholder={{ blurhash: 'L6PZfSi_.AyE_3t7t7R**0o#DgR4' }}
                    transition={150}
                    accessibilityElementsHidden
                  />
                ) : (
                  // Missing image → surface-soft placeholder + utensil glyph
                  // per rubric R2 — required, not optional. No grey void, no
                  // letter-avatar substitute on a photo surface.
                  <View style={styles.photoPlaceholder}>
                    <UtensilsCrossed
                      size={32}
                      color={customerColors.charcoal.soft}
                      accessibilityElementsHidden
                    />
                  </View>
                )}

                {/* Subtle charcoal scrim for heart legibility */}
                <View style={styles.photoScrim} pointerEvents="none" />

                {/* Heart toggle — top-right over the photo.
                    Wrapped in a View with pointerEvents so its touch area
                    doesn't bubble to the outer card Pressable. */}
                <View
                  style={styles.heartTouchable}
                  // Intercept touches here so the card press doesn't fire.
                  onStartShouldSetResponder={() => true}
                >
                  <Pressable
                    onPress={handleToggleFavorite}
                    hitSlop={8}
                    accessibilityRole="togglebutton"
                    accessibilityLabel={
                      isFavorited ? `Remove ${chef.name} from saved` : `Save ${chef.name}`
                    }
                    accessibilityState={{ checked: isFavorited }}
                    android_ripple={{ color: HEART_RIPPLE, borderless: true, radius: 20 }}
                  >
                    <Animated.View style={[styles.heartButton, heartAnimStyle]}>
                      <Bookmark
                        size={18}
                        color={isFavorited ? customerColors.coral.DEFAULT : customerColors.canvas}
                        fill={isFavorited ? customerColors.coral.DEFAULT : 'transparent'}
                      />
                    </Animated.View>
                  </Pressable>
                </View>
              </View>

              <View style={[styles.info, compact && styles.details]}>
                {/* Chef name + inline rating on the same line */}
                <View style={styles.nameRatingRow}>
                  <Text style={styles.chefName} numberOfLines={compact ? 2 : 1}>
                    {chef.name}
                  </Text>
                  {/* Sandbox kitchen. Only accounts on the test-mode allowlist
                      ever receive one of these from the API, so this renders for
                      nobody else — but a tester must be able to tell a fake
                      kitchen from a real one without opening it. */}
                  {chef.mode === 'test' && (
                    <View style={styles.testChip}>
                      <Text style={styles.testChipText}>TEST</Text>
                    </View>
                  )}
                  {chef.reviewCount === 0 ? (
                    // R1 — never render "★ 0.0 (0)". Zero reviews reads as
                    // "New" instead, so a fresh chef isn't shown as a bad one.
                    <View style={styles.newChip}>
                      <Text style={styles.newChipText}>New</Text>
                    </View>
                  ) : (
                    <View style={styles.ratingBlock}>
                      {/* Star is charcoal, NOT gold per spec */}
                      <Text style={styles.ratingStar}>★</Text>
                      <Text style={styles.ratingValue}>
                        {chef.rating.toFixed(1)}
                      </Text>
                      <Text style={styles.ratingCount}>
                        ({chef.reviewCount})
                      </Text>
                    </View>
                  )}
                </View>

                {compact && chef.cuisine ? (
                  <Text style={styles.cuisine} numberOfLines={1}>{chef.cuisine}</Text>
                ) : null}
                <Text style={styles.cuisine} numberOfLines={compact ? 2 : 1}>
                  {[
                    !compact && chef.cuisine,
                    chef.deliveryTime,
                    deliveryFeeLabel(chef.deliveryFee, chef.deliveryFeeFlat, chef.offersDelivery, chef.currency),
                  ].filter(Boolean).join(' · ')}
                </Text>

                {/* Hygiene / food-safety badge (#35): verified, non-expired FSSAI.
                    Restrained text, in keeping with the card's chrome-light style. */}
                {chef.foodSafetyBadge && (
                  <Text style={styles.foodSafe} numberOfLines={1}>
                    ✓ Food safety verified
                  </Text>
                )}

                {/* "Opening soon" / "Closing soon · N min" pill (Uber-Eats style),
                    shown only inside the 30-min window. Coral (attention) when the
                    kitchen is closing, neutral when it's about to open. */}
                {soonLabel && (
                  <View
                    style={[
                      styles.soonPill,
                      isClosingSoon ? styles.soonPillClosing : styles.soonPillOpening,
                    ]}
                  >
                    <Clock
                      size={11}
                      strokeWidth={2.2}
                      color={
                        isClosingSoon
                          ? customerColors.coral.pressed
                          : customerColors.charcoal.soft
                      }
                    />
                    <Text
                      style={[
                        styles.soonPillText,
                        isClosingSoon
                          ? styles.soonPillTextClosing
                          : styles.soonPillTextOpening,
                      ]}
                      numberOfLines={1}
                    >
                      {soonLabel}
                    </Text>
                  </View>
                )}

                {/* One meta line: open-state dot + delivery time · min-order.
                    Open/Closed folds in here instead of its own row — tighter
                    card, same information. The dot + word reflect real-time
                    availability, not just the accepting flag. */}
                <View style={styles.metaRow}>
                  <View
                    style={[
                      styles.openDot,
                      orderableNow ? styles.openDotOpen : styles.openDotClosed,
                    ]}
                  />
                  <Text style={styles.meta} numberOfLines={1}>
                    {[
                      statusWord,
                      chef.minimumOrder != null && chef.minimumOrder > 0
                        ? `Min ${formatMoney(chef.minimumOrder, chef.currency)}`
                        : undefined,
                    ]
                      .filter(Boolean)
                      .join(' · ')}
                  </Text>
                </View>

                {/* Server-supplied reason, rendered verbatim — the customer is
                    owed one, and a bare dimmed card is not it. */}
                {unorderable && (
                  <Text style={styles.unavailable} numberOfLines={2}>
                    {chef.unavailableMessage}
                  </Text>
                )}

                {/* Outside this chef's delivery range — they're listed because
                    they offer pickup. Restrained text, matching the card's
                    chrome-light style. Only shown when the app knows the
                    customer's location (deliverableToYou is defined). */}
                {chef.deliverableToYou === false && (
                  <Text style={styles.pickupOnly} numberOfLines={1}>
                    Pickup only · outside delivery area
                  </Text>
                )}

              </View>
            </View>
          )}
        </Pressable>
      </View>
    </View>
  );
}

const styles = StyleSheet.create({
  // Shadow on the outer wrapper; overflow on the inner clip — iOS pattern.
  outerShadow: {
    flex: 1,
  },
  innerClip: {
    flex: 1,
    backgroundColor: 'transparent',
  },
  card: {
    flex: 1,
    backgroundColor: 'transparent',
  },
  // iOS-only pressed treatment (Android gets android_ripple instead — see
  // the Pressable above). Per §3.5 motion contract: pressed scale 0.97.
  cardPressed: {
    opacity: 0.95,
    transform: [{ scale: 0.97 }],
  },
  // Dimmed enough to read as inert, not so far that the name stops being legible.
  cardUnorderable: {
    opacity: 0.55,
  },

  row: { flexDirection: 'row', alignItems: 'center', gap: 12 },
  thumbnail: { width: '30%', maxWidth: 112, aspectRatio: 1, borderRadius: 14 },
  details: { flex: 1, paddingTop: 0, paddingBottom: 0 },
  photoContainer: {
    width: '100%',
    aspectRatio: 16 / 9,
    position: 'relative',
    borderRadius: 8,
    overflow: 'hidden',
  },
  photo: {
    width: '100%',
    height: '100%',
  },
  photoPlaceholder: {
    width: '100%',
    height: '100%',
    backgroundColor: customerColors.surface.soft,
    alignItems: 'center',
    justifyContent: 'center',
  },
  // Subtle charcoal scrim — only enough to make the white heart legible.
  photoScrim: {
    ...StyleSheet.absoluteFill,
    backgroundColor: 'rgba(0,0,0,0.08)',
  },

  // Positioned touchable wrapper for the heart — absorbs touches so they
  // don't bubble up to the outer card Pressable. Must be absolutely placed
  // over the photo to match the heart button position.
  heartTouchable: {
    position: 'absolute',
    top: 0,
    right: 0,
    // Generous touch zone extends beyond the 32pt circle
    padding: 12,
  },

  // Heart button — white glyph on the scrim; filled coral when saved.
  heartButton: {
    width: 32,
    height: 32,
    borderRadius: 16,
    backgroundColor: 'rgba(0,0,0,0.25)',
    alignItems: 'center',
    justifyContent: 'center',
    // Minimum 44pt touch target via hitSlop on the Pressable
  },

  // --- Info block ---
  info: {
    paddingHorizontal: 0,
    paddingTop: 10,
    paddingBottom: 4,
    gap: 4,
  },

  nameRatingRow: {
    flexDirection: 'row',
    alignItems: 'flex-start',
    justifyContent: 'space-between',
    gap: 4,
  },
  chefName: {
    flex: 1,
    fontFamily: 'Inter-SemiBold',
    fontSize: 16,
    color: customerColors.charcoal.DEFAULT,
    letterSpacing: -0.2,
  },
  // R1 zero-review state — surface-soft bg + charcoal-soft text, never a
  // gold/coral badge (that's reserved for the accent).
  newChip: {
    flexShrink: 0,
    backgroundColor: customerColors.surface.soft,
    borderRadius: 9999,
    paddingHorizontal: 7,
    paddingVertical: 2,
  },
  testChip: {
    flexShrink: 0,
    backgroundColor: '#FDE68A',
    borderRadius: 9999,
    paddingHorizontal: 7,
    paddingVertical: 2,
  },
  testChipText: {
    fontFamily: 'Inter-SemiBold',
    fontSize: 10,
    letterSpacing: 0.4,
    color: '#78350F',
  },
  newChipText: {
    fontFamily: 'Inter-SemiBold',
    fontSize: 11,
    color: customerColors.charcoal.soft,
  },
  ratingBlock: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 2,
    flexShrink: 0,
  },
  // Star is charcoal (not gold) per spec §2 point 3
  ratingStar: {
    fontFamily: 'Inter-SemiBold',
    fontSize: 12,
    color: customerColors.charcoal.DEFAULT,
  },
  ratingValue: {
    fontFamily: 'Inter-SemiBold',
    fontSize: 12,
    color: customerColors.charcoal.DEFAULT,
    fontVariant: ['tabular-nums'],
  },
  ratingCount: {
    fontFamily: 'Inter',
    fontSize: 11,
    color: customerColors.charcoal.soft,
    fontVariant: ['tabular-nums'],
  },

  cuisine: {
    fontFamily: 'Inter',
    fontSize: 12,
    color: customerColors.charcoal.soft,
    letterSpacing: 0,
  },
  foodSafe: {
    fontFamily: 'Inter',
    fontSize: 12,
    fontWeight: '600',
    color: customerColors.success.DEFAULT, // functional success green (token; matches the web success badge)
    marginTop: 2,
  },
  metaRow: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 5,
  },
  openDot: {
    width: 6,
    height: 6,
    borderRadius: 3,
  },
  openDotOpen: {
    backgroundColor: customerColors.success.DEFAULT,
  },
  openDotClosed: {
    backgroundColor: customerColors.charcoal.soft,
    opacity: 0.4,
  },
  soonPill: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 4,
    alignSelf: 'flex-start',
    paddingHorizontal: 8,
    paddingVertical: 3,
    borderRadius: 6,
    marginTop: 4,
  },
  soonPillClosing: { backgroundColor: customerColors.coral.tint },
  soonPillOpening: { backgroundColor: customerColors.surface.soft },
  soonPillText: {
    fontFamily: 'Inter',
    fontSize: 11,
    fontWeight: '600',
    fontVariant: ['tabular-nums'],
  },
  soonPillTextClosing: { color: customerColors.coral.pressed },
  soonPillTextOpening: { color: customerColors.charcoal.soft },
  meta: {
    flex: 1,
    fontFamily: 'Inter',
    fontSize: 12,
    color: customerColors.charcoal.soft,
    letterSpacing: 0,
    fontVariant: ['tabular-nums'],
  },
  pickupOnly: {
    fontFamily: 'Inter',
    fontSize: 12,
    fontWeight: '600',
    color: customerColors.charcoal.soft,
    marginTop: 2,
  },
  unavailable: {
    fontFamily: 'Inter',
    fontSize: 12,
    lineHeight: 16,
    color: customerColors.charcoal.soft,
    marginTop: 4,
  },
});
