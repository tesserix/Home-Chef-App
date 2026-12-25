import { useEffect, useRef, useState } from 'react';
import {
  ActivityIndicator,
  Platform,
  Pressable,
  RefreshControl,
  ScrollView,
  StyleSheet,
  Switch,
  Text,
  TextInput,
  View,
} from 'react-native';
import { KeyboardStickyView } from 'react-native-keyboard-controller';
import { KeyboardAwareScrollView } from '@homechef/mobile-shared/ui';
import { SafeAreaView, useSafeAreaInsets } from 'react-native-safe-area-context';
import { router, useLocalSearchParams } from 'expo-router';
import { Image } from 'expo-image';
import * as ImagePicker from 'expo-image-picker';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Camera, ChevronLeft, ImagePlus, Plus, Share2 } from 'lucide-react-native';
import { multipartConfig, getServerErrorMessage } from '@homechef/mobile-shared/api';
import { theme } from '@homechef/mobile-shared/theme';
import { FssaiOfferCard } from '../components/vendor/FssaiOfferCard';
import { useToast, useAlert } from '@homechef/mobile-shared/ui';
import { api } from '../lib/api';
import { useStates } from '../hooks/useLocations';
import { ImageCropper } from '../components/ImageCropper';
import { DeliveryTierEditor } from '../components/vendor/DeliveryTierEditor';
import {
  DEFAULT_DELIVERY_FEE_CAP,
  type DeliveryFeeCap,
  type DeliveryTier,
  type TierRow,
  rowsFromTiers,
  tiersFromRows,
  validateTierRows,
} from '../lib/deliveryTiers';
import { focusedProfileSection } from '../lib/profileFocus';
import { SelectField } from '../components/SelectField';
import { useKitchenMarket } from '../hooks/useKitchenMarket';
import { currencySymbol } from '../lib/format';

// ---- Data types -----------------------------------------------------------
// Matches the backend GET /chef/profile response.

interface ChefProfile {
  id: string;
  businessName: string;
  description: string;
  profileImage?: string;
  bannerImage?: string;
  cuisines: string[];
  // 'kitchen' | 'bakery' (#1065) — a bakery gets the cake configurator on its
  // menu and its own customer-facing section.
  vertical?: string;
  sellsBakery?: boolean;
  specialties: string[];
  prepTime: string;
  minimumOrder: number;
  serviceRadius: number;
  acceptingOrders: boolean;
  offersPickup: boolean;
  offersSelfDelivery: boolean;
  // Self-delivery pricing + comfort radius (Phase 2). Fee =
  // baseFee + max(0, distanceKm − freeRadiusKm) × perKm, capped at maxFee
  // (0 = uncapped). maxDistanceKm drives a soft per-order warning only.
  selfDeliveryBaseFee: number;
  selfDeliveryFreeRadiusKm: number;
  selfDeliveryPerKm: number;
  selfDeliveryMaxFee: number;
  selfDeliveryMaxDistanceKm: number;
  // The chef's published distance→fee ladder. When set it overrides the
  // base/perKm formula above and is the exact fee the customer pays.
  selfDeliveryTiers: DeliveryTier[];
  deliveryFeeCap: DeliveryFeeCap;
  kitchenPhotos: string[];
  addressLine1: string;
  addressLine2: string;
  city: string;
  state: string;
  postalCode: string;
  verified: boolean;
}

interface UpdateChefProfilePayload {
  businessName?: string;
  vertical?: string;
  sellsBakery?: boolean;
  description?: string;
  cuisines?: string[];
  prepTime?: string;
  minimumOrder?: number;
  serviceRadius?: number;
  addressLine1?: string;
  addressLine2?: string;
  city?: string;
  state?: string;
  postalCode?: string;
  offersPickup?: boolean;
  offersSelfDelivery?: boolean;
  selfDeliveryBaseFee?: number;
  selfDeliveryFreeRadiusKm?: number;
  selfDeliveryPerKm?: number;
  selfDeliveryMaxFee?: number;
  selfDeliveryMaxDistanceKm?: number;
  selfDeliveryTiers?: DeliveryTier[];
}

// Preset lists — chip selectors instead of free-text input wherever the
// space is small enough that a chef shouldn't have to type. Keeps profile
// fast on a phone, eliminates spelling drift across kitchens.
const CUISINE_OPTIONS = [
  'North Indian',
  'South Indian',
  'Chinese',
  'Continental',
  'Bakery',
  'Snacks',
  'Beverages',
  'Other',
] as const;

const PREP_TIME_OPTIONS = ['15 min', '20 min', '30 min', '45 min', '60 min'] as const;

// Indian state list is now driven by the /api/v1/locations/countries/IN/states
// endpoint (see hooks/useLocations.ts) so we only maintain it in one place
// (the backend seeder). The hook is invoked inside ProfileScreen below.

function useChefProfile() {
  return useQuery<ChefProfile>({
    queryKey: ['chef', 'profile'],
    queryFn: () => api.get<ChefProfile>('/chef/profile').then((r) => r.data),
    staleTime: 60_000,
  });
}

function useUpdateProfile() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (payload: UpdateChefProfilePayload) =>
      api.put('/chef/profile', payload),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['chef', 'profile'] });
    },
  });
}

function useUploadProfileImage() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (uri: string) => {
      const formData = new FormData();
      const filename = uri.split('/').pop() ?? 'profile.jpg';
      const type = filename.endsWith('.png') ? 'image/png' : 'image/jpeg';
      formData.append('file', { uri, name: filename, type } as unknown as Blob);
      return api.post('/chef/profile-image', formData, multipartConfig());
    },
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['chef', 'profile'] });
    },
  });
}

function useUploadBannerImage() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (uri: string) => {
      const formData = new FormData();
      const filename = uri.split('/').pop() ?? 'cover.jpg';
      const type = filename.endsWith('.png') ? 'image/png' : 'image/jpeg';
      formData.append('file', { uri, name: filename, type } as unknown as Blob);
      return api.post('/chef/banner-image', formData, multipartConfig());
    },
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['chef', 'profile'] });
    },
  });
}

function useUploadKitchenPhoto() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (uri: string) => {
      const formData = new FormData();
      const filename = uri.split('/').pop() ?? 'kitchen.jpg';
      const type = filename.endsWith('.png') ? 'image/png' : 'image/jpeg';
      formData.append('file', { uri, name: filename, type } as unknown as Blob);
      return api.post('/chef/kitchen-photos', formData, multipartConfig());
    },
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['chef', 'profile'] });
    },
  });
}

// ---- Helpers ------------------------------------------------------------

function deriveInitials(name: string): string {
  const parts = name.trim().split(/\s+/).filter(Boolean);
  if (parts.length === 0) return 'C';
  if (parts.length === 1) return parts[0]!.slice(0, 2).toUpperCase();
  return (
    (parts[0]![0] ?? '') + (parts[parts.length - 1]![0] ?? '')
  ).toUpperCase();
}

function parseNumber(input: string): number {
  const n = Number(input.replace(/[^\d.]/g, ''));
  return Number.isFinite(n) && n >= 0 ? n : 0;
}

interface ChipProps {
  label: string;
  selected: boolean;
  onPress: () => void;
}

// Outlined-pill chip — ink border + ink fill when selected, mist hairline
// border + ink-soft label when unselected. Matches the onboarding
// kitchen-details cuisine row.
function Chip({ label, selected, onPress }: ChipProps) {
  return (
    <Pressable
      onPress={onPress}
      hitSlop={4}
      accessibilityRole="button"
      accessibilityState={{ selected }}
      accessibilityLabel={label}
      android_ripple={{ color: `${theme.colors.ink.DEFAULT}14`, borderless: false }}
    >
      {({ pressed }) => (
        <View
          style={[
            chipStyles.root,
            selected && chipStyles.rootSelected,
            pressed && Platform.OS === 'ios' && { opacity: 0.7 },
          ]}
        >
          <Text
            style={[
              chipStyles.label,
              selected && chipStyles.labelSelected,
            ]}
          >
            {label}
          </Text>
        </View>
      )}
    </Pressable>
  );
}

const chipStyles = StyleSheet.create({
  root: {
    paddingHorizontal: theme.spacing[3],
    paddingVertical: theme.spacing[2],
    borderRadius: theme.radius.full,
    borderWidth: 1,
    borderColor: theme.colors.mist.strong,
    backgroundColor: theme.colors.paper,
    minHeight: 36,
    justifyContent: 'center',
  },
  rootSelected: {
    borderColor: theme.colors.ink.DEFAULT,
    backgroundColor: theme.colors.ink.DEFAULT,
  },
  label: {
    fontFamily: 'Inter-SemiBold',
    fontSize: theme.typography.size.bodySm.size,
    color: theme.colors.ink.soft,
    letterSpacing: 0.1,
  },
  labelSelected: {
    color: theme.colors.paper,
  },
});

// ---- Sub-components -----------------------------------------------------

interface EditableFieldProps {
  label: string;
  value: string;
  onChangeText: (t: string) => void;
  multiline?: boolean;
  keyboardType?: 'default' | 'phone-pad' | 'decimal-pad';
  placeholder?: string;
  hasBorderBottom?: boolean;
}

function EditableField({
  label,
  value,
  onChangeText,
  multiline = false,
  keyboardType = 'default',
  placeholder,
  hasBorderBottom = true,
}: EditableFieldProps) {
  return (
    <>
      <View style={styles.editRow}>
        <Text style={styles.editLabel}>{label}</Text>
        <TextInput
          value={value}
          onChangeText={onChangeText}
          multiline={multiline}
          numberOfLines={multiline ? 4 : 1}
          textAlignVertical={multiline ? 'top' : 'center'}
          keyboardType={keyboardType}
          placeholder={placeholder}
          placeholderTextColor={theme.colors.ink.muted}
          style={[styles.editInput, multiline && styles.editInputMultiline]}
        />
      </View>
      {/* Inset hairline — skipped on the last row of a group card */}
      {hasBorderBottom ? <View style={styles.separator} /> : null}
    </>
  );
}

// ---- Screen -------------------------------------------------------------

export default function ProfileScreen() {
  const insets = useSafeAreaInsets();
  const { showAlert } = useAlert();
  const { data, isLoading, isError, refetch, isRefetching } = useChefProfile();
  const currency = useKitchenMarket()?.currency;
  const symbol = currencySymbol(currency);
  const updateMutation = useUpdateProfile();
  const uploadProfileImageMutation = useUploadProfileImage();
  const uploadBannerImageMutation = useUploadBannerImage();
  const uploadKitchenPhotoMutation = useUploadKitchenPhoto();
  const [cropUri, setCropUri] = useState<string | null>(null);
  const { show: showToast } = useToast();
  // Indian states from the reference-data API. Falls back to an empty
  // array until the request resolves — the chip strip just renders zero
  // chips during that brief window, no layout pop.
  const statesQuery = useStates();
  const indianStates = statesQuery.data ?? [];

  // Once a save succeeds, flip this flag so handleBack doesn't re-prompt
  // before the query invalidation refreshes `data`. Cleared in the data
  // useEffect when fresh server values arrive.
  const savedRef = useRef(false);

  // A chef arriving from More → Cakes & bakes lands on the KITCHEN block rather
  // than the top of a long form, where the opt-in is below the fold (#1065).
  const { section } = useLocalSearchParams<{ section?: string }>();
  const focusSection = focusedProfileSection(section);
  const scrollRef = useRef<React.ComponentRef<typeof ScrollView>>(null);
  const kitchenOffsetRef = useRef(0);
  const didFocusRef = useRef(false);

  // Profile is always-editable inline (no separate Edit mode) — closer to
  // iOS Settings + Notes than to a CMS dashboard. The save button stays
  // visible at the bottom and back prompts if dirty.
  const [businessName, setBusinessName] = useState('');
  const [description, setDescription] = useState('');
  const [cuisines, setCuisines] = useState<string[]>([]);
  const [vertical, setVertical] = useState('kitchen');
  // One store, both shelves (#1065): a meals kitchen can also sell bakes.
  const [sellsBakery, setSellsBakery] = useState(false);
  const [prepTime, setPrepTime] = useState('');
  const [minimumOrder, setMinimumOrder] = useState('');
  const [serviceRadius, setServiceRadius] = useState('');
  const [addressLine1, setAddressLine1] = useState('');
  const [addressLine2, setAddressLine2] = useState('');
  const [city, setCity] = useState('');
  const [stateName, setStateName] = useState('');
  const [postalCode, setPostalCode] = useState('');
  const [offersPickup, setOffersPickup] = useState(false);
  const [offersSelfDelivery, setOffersSelfDelivery] = useState(false);
  // Self-delivery pricing + comfort radius (strings while editing; parsed on
  // save). Only meaningful when offersSelfDelivery is on.
  const [selfDeliveryBaseFee, setSelfDeliveryBaseFee] = useState('');
  const [selfDeliveryFreeRadius, setSelfDeliveryFreeRadius] = useState('');
  const [selfDeliveryPerKm, setSelfDeliveryPerKm] = useState('');
  const [selfDeliveryMaxFee, setSelfDeliveryMaxFee] = useState('');
  const [selfDeliveryMaxDistance, setSelfDeliveryMaxDistance] = useState('');
  const [tierRows, setTierRows] = useState<TierRow[]>([]);
  // The server's ceiling on chef delivery pricing, so the editor can state the
  // limit rather than only rejecting a band after the chef types it.
  const deliveryFeeCap: DeliveryFeeCap = data?.deliveryFeeCap ?? DEFAULT_DELIVERY_FEE_CAP;

  // Dirty against last-known server values — drives the disabled state of
  // the always-visible save button and the back-discard prompt.
  const isDirty =
    !savedRef.current &&
    data !== undefined &&
    (businessName.trim() !== (data.businessName ?? '') ||
      description.trim() !== (data.description ?? '') ||
      JSON.stringify([...cuisines].sort()) !==
        JSON.stringify([...(data.cuisines ?? [])].sort()) ||
      vertical !== (data.vertical || 'kitchen') ||
      sellsBakery !== (data.sellsBakery ?? false) ||
      prepTime.trim() !== (data.prepTime ?? '') ||
      parseNumber(minimumOrder) !== (data.minimumOrder ?? 0) ||
      parseNumber(serviceRadius) !== (data.serviceRadius ?? 0) ||
      addressLine1.trim() !== (data.addressLine1 ?? '') ||
      addressLine2.trim() !== (data.addressLine2 ?? '') ||
      city.trim() !== (data.city ?? '') ||
      stateName.trim() !== (data.state ?? '') ||
      postalCode.trim() !== (data.postalCode ?? '') ||
      offersPickup !== (data.offersPickup ?? false) ||
      offersSelfDelivery !== (data.offersSelfDelivery ?? false) ||
      parseNumber(selfDeliveryBaseFee) !== (data.selfDeliveryBaseFee ?? 0) ||
      parseNumber(selfDeliveryFreeRadius) !==
        (data.selfDeliveryFreeRadiusKm ?? 0) ||
      parseNumber(selfDeliveryPerKm) !== (data.selfDeliveryPerKm ?? 0) ||
      parseNumber(selfDeliveryMaxFee) !== (data.selfDeliveryMaxFee ?? 0) ||
      parseNumber(selfDeliveryMaxDistance) !==
        (data.selfDeliveryMaxDistanceKm ?? 0) ||
      JSON.stringify(tiersFromRows(tierRows)) !==
        JSON.stringify(data.selfDeliveryTiers ?? []));

  // Sync local form state when data loads (including after a successful save
  // which invalidates the query and re-fetches). Clear savedRef so that
  // subsequent edits are tracked correctly against the fresh server values.
  useEffect(() => {
    if (data) {
      setBusinessName(data.businessName ?? '');
      setDescription(data.description ?? '');
      setCuisines(data.cuisines ?? []);
      setVertical(data.vertical || 'kitchen');
      setSellsBakery(data.sellsBakery ?? false);
      setPrepTime(data.prepTime ?? '');
      setMinimumOrder(
        data.minimumOrder ? String(data.minimumOrder) : '',
      );
      setServiceRadius(
        data.serviceRadius ? String(data.serviceRadius) : '',
      );
      setAddressLine1(data.addressLine1 ?? '');
      setAddressLine2(data.addressLine2 ?? '');
      setCity(data.city ?? '');
      setStateName(data.state ?? '');
      setPostalCode(data.postalCode ?? '');
      setOffersPickup(data.offersPickup ?? false);
      setOffersSelfDelivery(data.offersSelfDelivery ?? false);
      setSelfDeliveryBaseFee(
        data.selfDeliveryBaseFee ? String(data.selfDeliveryBaseFee) : '',
      );
      setSelfDeliveryFreeRadius(
        data.selfDeliveryFreeRadiusKm
          ? String(data.selfDeliveryFreeRadiusKm)
          : '',
      );
      setSelfDeliveryPerKm(
        data.selfDeliveryPerKm ? String(data.selfDeliveryPerKm) : '',
      );
      setSelfDeliveryMaxFee(
        data.selfDeliveryMaxFee ? String(data.selfDeliveryMaxFee) : '',
      );
      setSelfDeliveryMaxDistance(
        data.selfDeliveryMaxDistanceKm
          ? String(data.selfDeliveryMaxDistanceKm)
          : '',
      );
      setTierRows(rowsFromTiers(data.selfDeliveryTiers));
      savedRef.current = false;
    }
  }, [data]);

  function toggleCuisine(name: string) {
    setCuisines((prev) =>
      prev.includes(name) ? prev.filter((c) => c !== name) : [...prev, name],
    );
  }

  // Single source of truth for the save payload — used by both the footer
  // Save button and the back-press "Save" prompt so the two can't drift.
  function buildPayload(): UpdateChefProfilePayload {
    return {
      businessName: businessName.trim(),
      description: description.trim(),
      vertical,
      sellsBakery: vertical === 'bakery' || sellsBakery,
      cuisines,
      prepTime: prepTime.trim(),
      minimumOrder: parseNumber(minimumOrder),
      serviceRadius: parseNumber(serviceRadius),
      addressLine1: addressLine1.trim(),
      addressLine2: addressLine2.trim(),
      city: city.trim(),
      state: stateName.trim(),
      postalCode: postalCode.trim(),
      offersPickup,
      offersSelfDelivery,
      selfDeliveryBaseFee: parseNumber(selfDeliveryBaseFee),
      selfDeliveryFreeRadiusKm: parseNumber(selfDeliveryFreeRadius),
      selfDeliveryPerKm: parseNumber(selfDeliveryPerKm),
      selfDeliveryMaxFee: parseNumber(selfDeliveryMaxFee),
      selfDeliveryMaxDistanceKm: parseNumber(selfDeliveryMaxDistance),
      selfDeliveryTiers: tiersFromRows(tierRows),
    };
  }

  function handleSave() {
    if (!businessName.trim()) {
      showAlert(
        'Business name required',
        'Enter the name customers will see on the storefront.',
      );
      return;
    }
    const tierError = validateTierRows(tierRows, deliveryFeeCap, currency);
    if (tierError) {
      showAlert('Check your delivery pricing', tierError);
      return;
    }
    const payload = buildPayload();
    updateMutation.mutate(payload, {
      onSuccess: () => {
        // Mark clean immediately so isDirty evaluates false. The query
        // invalidation will re-fetch and reset savedRef via the data
        // useEffect, but that happens asynchronously — the toast and any
        // subsequent back press must not see stale dirty state.
        savedRef.current = true;
        showToast({ message: 'Profile saved', tone: 'success' });
      },
      onError: (err) =>
        showAlert('Save failed', getServerErrorMessage(err, 'Please try again.')),
    });
  }

  // Back press: if there are unsaved edits, give the chef a choice. The
  // "Save" option saves AND navigates back — no modal stacking. Discard
  // rolls form state to the last server values. Stay-on-page = cancel.
  function handleBack() {
    if (!isDirty) {
      router.back();
      return;
    }
    showAlert(
      'Save changes?',
      'You have unsaved profile edits. Save them before going back?',
      [
        { text: 'Keep editing', style: 'cancel' },
        {
          text: 'Discard',
          style: 'destructive',
          onPress: () => {
            router.back();
          },
        },
        {
          text: 'Save',
          onPress: () => {
            if (!businessName.trim()) {
              showAlert(
                'Business name required',
                'Enter the name customers will see on the storefront.',
              );
              return;
            }
            const payload = buildPayload();
            updateMutation.mutate(payload, {
              onSuccess: () => {
                savedRef.current = true;
                showToast({ message: 'Profile saved', tone: 'success' });
                router.back();
              },
              onError: (err) =>
                showAlert('Save failed', getServerErrorMessage(err, 'Please try again.')),
            });
          },
        },
      ],
    );
  }

  async function handlePickProfileImage() {
    const result = await ImagePicker.launchImageLibraryAsync({
      mediaTypes: ['images'],
      allowsEditing: true,
      aspect: [1, 1],
      quality: 0.85,
    });
    if (!result.canceled && result.assets[0]) {
      uploadProfileImageMutation.mutate(result.assets[0].uri, {
        onError: (err) =>
          showAlert('Upload failed', getServerErrorMessage(err, 'Failed to upload photo.')),
      });
    }
  }

  async function handlePickBannerImage() {
    // Pick the full image (no native square editor) — the chef frames the
    // 16:9 crop in our ImageCropper, which iOS's allowsEditing can't do.
    const result = await ImagePicker.launchImageLibraryAsync({
      mediaTypes: ['images'],
      quality: 1,
    });
    if (!result.canceled && result.assets[0]) {
      setCropUri(result.assets[0].uri);
    }
  }

  function handleCoverCropped(croppedUri: string) {
    setCropUri(null);
    uploadBannerImageMutation.mutate(croppedUri, {
      onError: (err) =>
        showAlert('Upload failed', getServerErrorMessage(err, 'Failed to upload cover.')),
      onSuccess: () => showToast({ message: 'Cover photo updated.', tone: 'success' }),
    });
  }

  async function handleAddKitchenPhoto() {
    const result = await ImagePicker.launchImageLibraryAsync({
      mediaTypes: ['images'],
      allowsEditing: true,
      aspect: [4, 3],
      quality: 0.85,
    });
    if (!result.canceled && result.assets[0]) {
      uploadKitchenPhotoMutation.mutate(result.assets[0].uri, {
        onError: (err) =>
          showAlert('Upload failed', getServerErrorMessage(err, 'Failed to upload photo.')),
        onSuccess: () => showToast({ message: 'Kitchen photo added.', tone: 'success' }),
      });
    }
  }

  // ---- Loading & error states -------------------------------------------

  if (isLoading) {
    return (
      <SafeAreaView style={styles.centeredFill} edges={['top', 'left', 'right']}>
        <ActivityIndicator size="large" color={theme.colors.ink.DEFAULT} />
      </SafeAreaView>
    );
  }

  if (isError) {
    return (
      <SafeAreaView style={styles.centeredFill} edges={['top', 'left', 'right']}>
        <Text style={styles.errorBody}>Failed to load profile</Text>
        <Pressable
          onPress={() => refetch()}
          accessibilityRole="button"
          accessibilityLabel="Retry loading profile"
          android_ripple={{ color: `${theme.colors.paper}33`, borderless: false }}
        >
          {({ pressed }) => (
            <View
              style={[
                styles.errorBtn,
                pressed && Platform.OS === 'ios' && { opacity: 0.85 },
              ]}
            >
              <Text style={styles.errorBtnLabel}>Retry</Text>
            </View>
          )}
        </Pressable>
      </SafeAreaView>
    );
  }

  const initials = deriveInitials(data?.businessName ?? 'Chef');

  // ---- Render ------------------------------------------------------------

  return (
    <SafeAreaView style={styles.root} edges={['top', 'left', 'right']}>
      <View style={{ flex: 1 }}>
        {/* Command bar: back left, title center, no right action (the
            sticky Save footer below replaces the Edit/Cancel toggle).
            Back uses handleBack so dirty edits prompt before navigation. */}
        <View style={styles.commandBar}>
          <Pressable
            onPress={handleBack}
            hitSlop={8}
            accessibilityRole="button"
            accessibilityLabel="Go back"
            android_ripple={{ color: `${theme.colors.ink.DEFAULT}14`, borderless: true }}
          >
            {({ pressed }) => (
              <View
                style={[
                  styles.backBtn,
                  pressed && Platform.OS === 'ios' && { opacity: 0.6 },
                ]}
              >
                <ChevronLeft size={22} color={theme.colors.ink.DEFAULT} strokeWidth={2} />
              </View>
            )}
          </Pressable>
          <Text style={styles.commandTitle}>Profile</Text>
          {/* Share the kitchen's public page. Sits here because the page it
              shares is the one this screen edits. */}
          <Pressable
            onPress={() => router.push('/promote')}
            hitSlop={8}
            accessibilityRole="button"
            accessibilityLabel="Promote your kitchen"
            android_ripple={{ color: `${theme.colors.ink.DEFAULT}14`, borderless: true }}
          >
            {({ pressed }) => (
              <View
                style={[
                  styles.backBtn,
                  pressed && Platform.OS === 'ios' && { opacity: 0.6 },
                ]}
              >
                <Share2 size={20} color={theme.colors.ink.DEFAULT} strokeWidth={2} />
              </View>
            )}
          </Pressable>
        </View>

        <KeyboardAwareScrollView
          ref={scrollRef}
          style={styles.scroll}
          bottomOffset={FOOTER_CLEARANCE}
          contentContainerStyle={styles.scrollContent}
          refreshControl={
            <RefreshControl
              refreshing={isRefetching}
              onRefresh={() => { void refetch(); }}
              tintColor={theme.colors.ink.DEFAULT}
            />
          }
          showsVerticalScrollIndicator={false}
          keyboardShouldPersistTaps="handled"
        >
          {/* Cover photo — the hero customers see on your listing */}
          <Pressable
            onPress={handlePickBannerImage}
            disabled={uploadBannerImageMutation.isPending}
            accessibilityRole="button"
            accessibilityLabel="Change cover photo"
            android_ripple={{ color: `${theme.colors.ink.DEFAULT}14`, borderless: false }}
          >
            {({ pressed }) => (
              // Layout lives on this inner View — a Pressable with a
              // function `style` returning an array drops height/bg/border
              // on iOS, which collapsed (or blew out) the cover box.
              <View
                style={[
                  styles.coverWrapper,
                  pressed && Platform.OS === 'ios' && { opacity: 0.9 },
                ]}
              >
                {data?.bannerImage ? (
                  <Image
                    source={{ uri: data.bannerImage }}
                    style={styles.coverImage}
                    contentFit="cover"
                    placeholder={{ blurhash: 'L6PZfSi_.AyE_3t7t7R**0o#DgR4' }}
                    transition={150}
                  />
                ) : (
                  <View style={styles.coverPlaceholder}>
                    <ImagePlus
                      size={22}
                      color={theme.colors.ink.muted}
                      strokeWidth={1.75}
                    />
                    <Text style={styles.coverPlaceholderText}>Add a cover photo</Text>
                    <Text style={styles.coverPlaceholderHint}>
                      Shown to customers on your listing
                    </Text>
                  </View>
                )}
                <View style={styles.coverBadge}>
                  {uploadBannerImageMutation.isPending ? (
                    <ActivityIndicator
                      size="small"
                      color={theme.colors.ink.DEFAULT}
                    />
                  ) : (
                    <Camera size={14} color={theme.colors.ink.DEFAULT} strokeWidth={2} />
                  )}
                </View>
              </View>
            )}
          </Pressable>

          {/* Identity block */}
          <View style={styles.identityBlock}>
            <Pressable
              onPress={handlePickProfileImage}
              disabled={uploadProfileImageMutation.isPending}
              accessibilityRole="button"
              accessibilityLabel="Change profile photo"
              android_ripple={{ color: `${theme.colors.ink.DEFAULT}14`, borderless: true }}
            >
              {({ pressed }) => (
                <View
                  style={[
                    styles.avatarWrapper,
                    pressed && Platform.OS === 'ios' && { opacity: 0.85 },
                  ]}
                >
                  {data?.profileImage ? (
                    <Image
                      source={{ uri: data.profileImage }}
                      style={styles.avatarImage}
                      contentFit="cover"
                      placeholder={{ blurhash: 'L6PZfSi_.AyE_3t7t7R**0o#DgR4' }}
                      transition={150}
                    />
                  ) : (
                    <View style={styles.avatarFallback}>
                      <Text style={styles.avatarInitials}>{initials}</Text>
                    </View>
                  )}
                  <View style={styles.avatarBadge}>
                    {uploadProfileImageMutation.isPending ? (
                      <ActivityIndicator size="small" color={theme.colors.ink.DEFAULT} />
                    ) : (
                      <Camera size={14} color={theme.colors.ink.DEFAULT} strokeWidth={2} />
                    )}
                  </View>
                </View>
              )}
            </Pressable>

            <View style={styles.identityText}>
              <Text style={styles.identityName} numberOfLines={1}>
                {data?.businessName || 'Your kitchen'}
              </Text>
              {/* Verified is operational-positive status → success green;
                  pending is neutral, not an error (spec §2 / vendor
                  reconciliation). */}
              <View
                style={[
                  styles.verifiedChip,
                  {
                    backgroundColor: data?.verified
                      ? theme.colors.success.tint
                      : theme.colors.mist.DEFAULT,
                  },
                ]}
              >
                <Text
                  style={[
                    styles.verifiedChipLabel,
                    {
                      color: data?.verified
                        ? theme.colors.success.soft
                        : theme.colors.ink.soft,
                    },
                  ]}
                >
                  {data?.verified ? 'Verified chef' : 'Pending verification'}
                </Text>
              </View>
            </View>
          </View>

          {/* Licensing — an existing chef's way into the FSSAI filing service,
              which they otherwise only meet during onboarding. Self-hiding. */}
          <Text style={styles.sectionLabel}>LICENSING</Text>
          <FssaiOfferCard />

          {/* BUSINESS section — name + description, what customers see */}
          <Text style={styles.sectionLabel}>BUSINESS</Text>
          <View style={styles.hairlineGroup}>
            <EditableField
              label="Business name"
              value={businessName}
              onChangeText={setBusinessName}
              placeholder="The name customers see"
            />
            <EditableField
              label="Description"
              value={description}
              onChangeText={setDescription}
              multiline
              placeholder="One or two sentences about your kitchen"
              hasBorderBottom={false}
            />
          </View>

          {/* KITCHEN section — cuisines + prep time as preset pills,
              minimum order + service radius as small numeric inputs. Less
              typing, less spelling drift. */}
          <Text
            style={styles.sectionLabel}
            onLayout={(e) => {
              kitchenOffsetRef.current = e.nativeEvent.layout.y;
              if (!focusSection || didFocusRef.current) return;
              didFocusRef.current = true;
              scrollRef.current?.scrollTo({
                y: Math.max(kitchenOffsetRef.current - 12, 0),
                animated: true,
              });
            }}
          >
            KITCHEN
          </Text>
          <View style={styles.hairlineGroup}>
            <View style={styles.chipFieldRow}>
              <Text style={styles.chipFieldLabel}>You sell</Text>
              <View style={styles.chipWrap}>
                {[
                  { value: 'kitchen', label: 'Cooked meals' },
                  { value: 'bakery', label: 'Bakes' },
                ].map((opt) => (
                  <Chip
                    key={opt.value}
                    label={opt.label}
                    selected={vertical === opt.value}
                    onPress={() => setVertical(opt.value)}
                  />
                ))}
              </View>
            </View>
            {/* A meals kitchen can add a bakery shelf without becoming a bakery:
                its bakes then appear in the customer's Bakery section (#1065). */}
            {vertical === 'kitchen' ? (
              <View style={styles.chipFieldRow}>
                <Text style={styles.chipFieldLabel}>Also bakes</Text>
                <View style={styles.chipWrap}>
                  <Chip
                    label="I also sell cakes and bakes"
                    selected={sellsBakery}
                    onPress={() => setSellsBakery(!sellsBakery)}
                  />
                </View>
              </View>
            ) : null}
            <View style={styles.chipFieldRow}>
              <Text style={styles.chipFieldLabel}>Cuisines</Text>
              <View style={styles.chipWrap}>
                {CUISINE_OPTIONS.map((cuisine) => (
                  <Chip
                    key={cuisine}
                    label={cuisine}
                    selected={cuisines.includes(cuisine)}
                    onPress={() => toggleCuisine(cuisine)}
                  />
                ))}
              </View>
            </View>
            <View style={styles.chipFieldRow}>
              <Text style={styles.chipFieldLabel}>Prep time</Text>
              <View style={styles.chipWrap}>
                {PREP_TIME_OPTIONS.map((opt) => (
                  <Chip
                    key={opt}
                    label={opt}
                    selected={prepTime === opt}
                    onPress={() => setPrepTime(opt)}
                  />
                ))}
              </View>
            </View>
            <EditableField
              label={`Minimum order (${symbol})`}
              value={minimumOrder}
              onChangeText={setMinimumOrder}
              keyboardType="decimal-pad"
              placeholder="0"
            />
            <EditableField
              label="Service radius (km)"
              value={serviceRadius}
              onChangeText={setServiceRadius}
              keyboardType="decimal-pad"
              placeholder="10"
              hasBorderBottom={false}
            />
          </View>

          {/* ADDRESS section — editable post-onboarding now that the
              backend's UpdateChefProfileRequest accepts the address
              pointer fields. State is a horizontal scrollable chip strip
              to avoid free-text spelling drift. */}
          <Text style={styles.sectionLabel}>ADDRESS</Text>
          <View style={styles.hairlineGroup}>
            <EditableField
              label="Address line 1"
              value={addressLine1}
              onChangeText={setAddressLine1}
              placeholder="Street, building, area"
            />
            <EditableField
              label="Address line 2 (optional)"
              value={addressLine2}
              onChangeText={setAddressLine2}
              placeholder="Landmark, floor, apartment"
            />
            <EditableField
              label="City"
              value={city}
              onChangeText={setCity}
              placeholder="e.g. Bengaluru"
            />
            {/* A dropdown, not a chip strip: 36 states never fit, and the
                saved value has to be visible without scrolling to find it. */}
            <SelectField
              label="State"
              value={stateName}
              options={indianStates.map((s) => s.name)}
              onChange={setStateName}
              placeholder="Select your state"
              searchPlaceholder="Search states"
              loading={statesQuery.isLoading}
            />
            <EditableField
              label="Postal code"
              value={postalCode}
              onChangeText={setPostalCode}
              keyboardType="decimal-pad"
              placeholder="6-digit PIN"
              hasBorderBottom={false}
            />
          </View>

          {/* FULFILLMENT — pickup + self-delivery opt-in toggles */}
          <Text style={styles.sectionLabel}>FULFILLMENT</Text>
          <View style={styles.hairlineGroup}>
            <View style={styles.toggleRow}>
              <View style={{ flex: 1 }}>
                <Text style={styles.toggleLabel}>Allow customer pickup</Text>
                <Text style={styles.toggleHint}>
                  Customers can collect their order from your kitchen.
                </Text>
              </View>
              <Switch
                value={offersPickup}
                onValueChange={setOffersPickup}
                accessibilityLabel="Allow customer pickup"
              />
            </View>
            <View style={styles.separator} />
            <View style={styles.toggleRow}>
              <View style={{ flex: 1 }}>
                <Text style={styles.toggleLabel}>I deliver myself</Text>
                <Text style={styles.toggleHint}>
                  You deliver orders to the customer. You'll see their full
                  address + phone for these orders. Set your pricing below
                  (leave blank for free).
                </Text>
              </View>
              <Switch
                value={offersSelfDelivery}
                onValueChange={setOffersSelfDelivery}
                accessibilityLabel="I deliver orders myself"
              />
            </View>
          </View>

          {/* Self-delivery pricing + comfort radius — only relevant when the
              chef delivers themselves. A published ladder overrides the
              base/perKm formula entirely; without one, fee = base + max(0,
              distance − freeRadius) × perKm, capped at maxFee. */}
          {offersSelfDelivery ? (
            <>
              <Text style={styles.sectionLabel}>DELIVERY PRICE BY DISTANCE</Text>
              <DeliveryTierEditor
                rows={tierRows}
                cap={deliveryFeeCap}
                onChange={setTierRows}
                currency={currency}
              />

              <Text style={styles.sectionLabel}>SELF-DELIVERY PRICING</Text>
              <View style={styles.hairlineGroup}>
                <EditableField
                  label={`Base fee (${symbol})`}
                  value={selfDeliveryBaseFee}
                  onChangeText={setSelfDeliveryBaseFee}
                  keyboardType="decimal-pad"
                  placeholder="0"
                />
                <EditableField
                  label="Free within (km)"
                  value={selfDeliveryFreeRadius}
                  onChangeText={setSelfDeliveryFreeRadius}
                  keyboardType="decimal-pad"
                  placeholder="0"
                />
                <EditableField
                  label={`Per km beyond (${symbol})`}
                  value={selfDeliveryPerKm}
                  onChangeText={setSelfDeliveryPerKm}
                  keyboardType="decimal-pad"
                  placeholder="0"
                />
                <EditableField
                  label={`Max fee (${symbol})`}
                  value={selfDeliveryMaxFee}
                  onChangeText={setSelfDeliveryMaxFee}
                  keyboardType="decimal-pad"
                  placeholder="0 = uncapped"
                  hasBorderBottom={false}
                />
              </View>
              <Text style={styles.fieldGroupHint}>
                Used only when you haven't set distance bands above. Leave
                everything blank to deliver for free.
              </Text>

              <Text style={styles.sectionLabel}>DELIVERY RANGE</Text>
              <View style={styles.hairlineGroup}>
                <EditableField
                  label="Deliver within (km)"
                  value={selfDeliveryMaxDistance}
                  onChangeText={setSelfDeliveryMaxDistance}
                  keyboardType="decimal-pad"
                  placeholder="Blank = 10 km default"
                  hasBorderBottom={false}
                />
              </View>
              <Text style={styles.fieldGroupHint}>
                How far you'll deliver. Customers beyond this can't place a delivery
                order (they'll be offered pickup). Leave blank to use the platform's
                10 km default — raise or lower it to suit your kitchen.
              </Text>
            </>
          ) : null}

          {/* KITCHEN PHOTOS — horizontal strip inside its own white card */}
          <Text style={styles.sectionLabel}>KITCHEN PHOTOS</Text>
          <View style={styles.photosCard}>
            <ScrollView
              horizontal
              showsHorizontalScrollIndicator={false}
              contentContainerStyle={styles.photoStrip}
            >
            {(data?.kitchenPhotos ?? []).slice(0, 5).map((url, idx) => (
              <Image
                key={`kp-${idx}-${url}`}
                source={{ uri: url }}
                style={styles.photoThumb}
                contentFit="cover"
                placeholder={{ blurhash: 'L6PZfSi_.AyE_3t7t7R**0o#DgR4' }}
                transition={150}
              />
            ))}
            {(data?.kitchenPhotos?.length ?? 0) < 5 && (
              <Pressable
                onPress={handleAddKitchenPhoto}
                disabled={uploadKitchenPhotoMutation.isPending}
                accessibilityRole="button"
                accessibilityLabel="Add kitchen photo"
                android_ripple={{ color: `${theme.colors.ink.DEFAULT}14`, borderless: false }}
              >
                {({ pressed }) => (
                  <View
                    style={[
                      styles.photoAddSlot,
                      pressed && Platform.OS === 'ios' && { opacity: 0.7 },
                    ]}
                  >
                    {uploadKitchenPhotoMutation.isPending ? (
                      <ActivityIndicator size="small" color={theme.colors.ink.soft} />
                    ) : (
                      <Plus size={22} color={theme.colors.ink.muted} strokeWidth={1.75} />
                    )}
                  </View>
                )}
              </Pressable>
            )}
            </ScrollView>
          </View>
        </KeyboardAwareScrollView>

        {/* Always-visible save footer. Disabled state when nothing
            changed yet — the chef can see the button is there waiting,
            no hunting for an Edit toggle. */}
        <KeyboardStickyView style={styles.stickyFooter} offset={{ opened: insets.bottom }}>
          <SafeAreaView edges={['bottom']} style={styles.stickyFooterInner}>
            <Pressable
              onPress={handleSave}
              disabled={updateMutation.isPending || !isDirty}
              accessibilityRole="button"
              accessibilityLabel="Save profile"
              accessibilityState={{ disabled: !isDirty }}
              android_ripple={
                updateMutation.isPending || !isDirty
                  ? undefined
                  : { color: `${theme.colors.paper}33`, borderless: false }
              }
            >
              {({ pressed }) => (
                <View
                  style={[
                    styles.saveBtn,
                    !isDirty && styles.saveBtnDisabled,
                    (pressed || updateMutation.isPending) &&
                      Platform.OS === 'ios' && { opacity: 0.85 },
                  ]}
                >
                  {updateMutation.isPending ? (
                    <ActivityIndicator color={theme.colors.paper} />
                  ) : (
                    <Text
                      style={[
                        styles.saveBtnLabel,
                        !isDirty && styles.saveBtnLabelDisabled,
                      ]}
                    >
                      {isDirty ? 'Save changes' : 'No changes to save'}
                    </Text>
                  )}
                </View>
              )}
            </Pressable>
          </SafeAreaView>
        </KeyboardStickyView>
      </View>

      <ImageCropper
        uri={cropUri}
        aspect={16 / 9}
        onCancel={() => setCropUri(null)}
        onCropped={handleCoverCropped}
      />
    </SafeAreaView>
  );
}

// ---- Styles -------------------------------------------------------------

// Height of the pinned Save bar above the keyboard, plus breathing room.
const FOOTER_CLEARANCE = 88;

const styles = StyleSheet.create({
  root: { flex: 1, backgroundColor: theme.colors.bone },
  centeredFill: {
    flex: 1,
    alignItems: 'center',
    justifyContent: 'center',
    paddingHorizontal: theme.spacing[6],
    backgroundColor: theme.colors.bone,
  },

  // Command bar
  commandBar: {
    flexDirection: 'row',
    alignItems: 'center',
    paddingHorizontal: theme.spacing[4],
    paddingTop: theme.spacing[3],
    paddingBottom: theme.spacing[3],
  },
  backBtn: {
    minWidth: 48,
    minHeight: 44,
    justifyContent: 'center',
  },
  commandTitle: {
    flex: 1,
    textAlign: 'center',
    fontFamily: 'Geist-Bold',
    fontSize: 28,
    lineHeight: 32,
    letterSpacing: -0.3,
    color: theme.colors.ink.DEFAULT,
  },
  commandSpacer: { width: 48 },

  // Cover photo — wide hero card at the top of the profile.
  coverWrapper: {
    height: 150,
    borderRadius: theme.radius.lg,
    backgroundColor: theme.colors.bone,
    borderWidth: StyleSheet.hairlineWidth,
    borderColor: theme.colors.mist.DEFAULT,
    overflow: 'hidden',
    marginBottom: theme.spacing[4],
    justifyContent: 'center',
  },
  coverImage: {
    // Pin to the wrapper's bounds so the photo can never push the 160px
    // box taller — `contentFit="cover"` then crops to fill. (A percentage
    // height on expo-image falls back to the image's intrinsic size and
    // blows out the layout.)
    ...StyleSheet.absoluteFill,
  },
  coverPlaceholder: {
    flex: 1,
    alignItems: 'center',
    justifyContent: 'center',
    gap: theme.spacing[1],
  },
  coverPlaceholderText: {
    fontFamily: 'Inter-SemiBold',
    fontSize: theme.typography.size.bodySm.size,
    color: theme.colors.ink.soft,
  },
  coverPlaceholderHint: {
    fontFamily: 'Inter',
    fontSize: theme.typography.size.caption.size,
    color: theme.colors.ink.muted,
  },
  coverBadge: {
    position: 'absolute',
    right: theme.spacing[3],
    bottom: theme.spacing[3],
    width: 32,
    height: 32,
    borderRadius: 16,
    backgroundColor: theme.colors.paper,
    alignItems: 'center',
    justifyContent: 'center',
    ...theme.shadow[1],
  },

  scroll: { flex: 1 },
  scrollContent: {
    paddingBottom: 120,
  },

  // Identity block — its own white card on the bone canvas (spec §1)
  identityBlock: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: theme.spacing[4],
    paddingHorizontal: theme.spacing[4],
    paddingVertical: theme.spacing[5],
    backgroundColor: theme.colors.paper,
    borderRadius: theme.radius.lg,
    marginHorizontal: theme.spacing[4],
    marginBottom: theme.spacing[6],
    ...theme.shadow[1],
  },
  avatarWrapper: {
    width: 72,
    height: 72,
    borderRadius: theme.radius.full,
    overflow: 'visible',
  },
  avatarImage: {
    width: 72,
    height: 72,
    borderRadius: theme.radius.full,
  },
  avatarFallback: {
    width: 72,
    height: 72,
    borderRadius: theme.radius.full,
    backgroundColor: theme.colors.ink.DEFAULT,
    alignItems: 'center',
    justifyContent: 'center',
  },
  avatarInitials: {
    fontFamily: 'Inter-SemiBold',
    fontSize: 20,
    color: theme.colors.paper,
    letterSpacing: 0.5,
  },
  avatarBadge: {
    position: 'absolute',
    bottom: 0,
    right: 0,
    width: 24,
    height: 24,
    borderRadius: 12,
    backgroundColor: theme.colors.bone,
    borderWidth: 1.5,
    borderColor: theme.colors.paper,
    alignItems: 'center',
    justifyContent: 'center',
  },
  identityText: { flex: 1 },
  identityName: {
    fontFamily: 'Inter-SemiBold',
    fontSize: theme.typography.size.body.size,
    color: theme.colors.ink.DEFAULT,
  },
  // Verification status pill (UI-V2-SPEC §2) — replaces the plain caption.
  verifiedChip: {
    alignSelf: 'flex-start',
    marginTop: theme.spacing[1],
    paddingHorizontal: theme.spacing[2],
    paddingVertical: 3,
    borderRadius: theme.radius.full,
  },
  verifiedChipLabel: {
    fontFamily: 'Inter-SemiBold',
    fontSize: theme.typography.size.caption.size,
  },

  // Section label
  sectionLabel: {
    fontFamily: 'Inter-SemiBold',
    fontSize: theme.typography.size.caption.size,
    letterSpacing: 1.4,
    color: theme.colors.ink.muted,
    paddingHorizontal: theme.spacing[4],
    marginBottom: theme.spacing[2],
  },

  // Section group card — white surface on the bone canvas (spec §1).
  // Name kept from the v1 hairline layout to avoid call-site churn.
  hairlineGroup: {
    backgroundColor: theme.colors.paper,
    borderRadius: theme.radius.lg,
    marginHorizontal: theme.spacing[4],
    marginBottom: theme.spacing[6],
    paddingBottom: theme.spacing[1],
    ...theme.shadow[1],
  },
  // Inset hairline separator — aligned to row text, not edge-to-edge
  separator: {
    height: StyleSheet.hairlineWidth,
    backgroundColor: theme.colors.mist.DEFAULT,
    marginLeft: theme.spacing[4],
  },

  // Editable field
  editRow: {
    paddingHorizontal: theme.spacing[4],
    paddingTop: theme.spacing[3],
    paddingBottom: theme.spacing[2],
  },
  editLabel: {
    fontFamily: 'Inter',
    fontSize: theme.typography.size.caption.size,
    color: theme.colors.ink.muted,
    letterSpacing: 0.3,
    marginBottom: theme.spacing[1],
  },
  // Bone input box inside the white group card (spec §1 surface flip)
  editInput: {
    fontFamily: 'Inter',
    fontSize: theme.typography.size.body.size,
    color: theme.colors.ink.DEFAULT,
    minHeight: 44,
    paddingVertical: theme.spacing[2],
    paddingHorizontal: theme.spacing[3],
    backgroundColor: theme.colors.bone,
    borderRadius: theme.radius.md,
  },
  editInputMultiline: {
    minHeight: 88,
    lineHeight: 22,
    paddingTop: theme.spacing[3],
  },

  // Kitchen photo strip — white card wrapping the horizontal scroll
  photosCard: {
    backgroundColor: theme.colors.paper,
    borderRadius: theme.radius.lg,
    marginHorizontal: theme.spacing[4],
    marginBottom: theme.spacing[6],
    ...theme.shadow[1],
  },
  photoStrip: {
    paddingHorizontal: theme.spacing[4],
    paddingVertical: theme.spacing[4],
    gap: theme.spacing[3],
    flexDirection: 'row',
    alignItems: 'center',
  },
  photoThumb: {
    width: 90,
    height: 90,
    borderRadius: theme.radius.DEFAULT,
  },
  photoAddSlot: {
    width: 90,
    height: 90,
    borderRadius: theme.radius.DEFAULT,
    borderWidth: 1,
    borderStyle: 'dashed',
    borderColor: theme.colors.mist.strong,
    alignItems: 'center',
    justifyContent: 'center',
    backgroundColor: theme.colors.paper,
  },

  // Sticky Save footer — paper surface lifted off the canvas with a
  // top shadow instead of a hairline (spec §6-style top elevation)
  stickyFooter: {
    position: 'absolute',
    bottom: 0,
    left: 0,
    right: 0,
    backgroundColor: theme.colors.paper,
    shadowColor: theme.colors.ink.DEFAULT,
    shadowOffset: { width: 0, height: -2 },
    shadowOpacity: 0.06,
    shadowRadius: 12,
    elevation: 8,
  },
  stickyFooterInner: {
    paddingHorizontal: theme.spacing[4],
    paddingTop: theme.spacing[3],
  },
  saveBtn: {
    backgroundColor: theme.colors.ink.DEFAULT,
    borderRadius: theme.radius.md,
    paddingVertical: theme.spacing[4],
    alignItems: 'center',
    minHeight: 52,
    justifyContent: 'center',
  },
  saveBtnDisabled: {
    backgroundColor: theme.colors.mist.DEFAULT,
  },
  saveBtnLabel: {
    fontFamily: 'Inter-SemiBold',
    fontSize: theme.typography.size.body.size,
    color: theme.colors.paper,
    letterSpacing: 0.2,
  },
  saveBtnLabelDisabled: {
    color: theme.colors.ink.muted,
  },

  // Chip field — label above a wrapping flex row of Chip pills
  chipFieldRow: {
    paddingHorizontal: theme.spacing[4],
    paddingTop: theme.spacing[3],
    paddingBottom: theme.spacing[3],
  },
  chipFieldLabel: {
    fontFamily: 'Inter',
    fontSize: theme.typography.size.caption.size,
    color: theme.colors.ink.muted,
    letterSpacing: 0.3,
    marginBottom: theme.spacing[2],
  },
  chipWrap: {
    flexDirection: 'row',
    flexWrap: 'wrap',
    gap: theme.spacing[2],
  },

  // Pickup toggle row — matches the hairlineGroup container
  toggleRow: {
    flexDirection: 'row',
    alignItems: 'center',
    paddingHorizontal: theme.spacing[4],
    paddingVertical: theme.spacing[4],
    gap: theme.spacing[4],
  },
  toggleLabel: {
    fontFamily: 'Inter-SemiBold',
    fontSize: theme.typography.size.body.size,
    color: theme.colors.ink.DEFAULT,
    marginBottom: theme.spacing[1],
  },
  toggleHint: {
    fontFamily: 'Inter',
    fontSize: theme.typography.size.caption.size,
    color: theme.colors.ink.muted,
  },
  // Caption under a field group — pulled up to sit close to the group it
  // explains, since hairlineGroup carries a large bottom margin.
  fieldGroupHint: {
    fontFamily: 'Inter',
    fontSize: theme.typography.size.caption.size,
    color: theme.colors.ink.muted,
    lineHeight: 18,
    paddingHorizontal: theme.spacing[4],
    marginTop: -theme.spacing[4],
    marginBottom: theme.spacing[6],
  },

  // Error state
  errorBody: {
    fontFamily: 'Inter',
    fontSize: theme.typography.size.body.size,
    color: theme.colors.ink.muted,
    marginBottom: theme.spacing[4],
  },
  errorBtn: {
    backgroundColor: theme.colors.ink.DEFAULT,
    borderRadius: theme.radius.md,
    paddingHorizontal: theme.spacing[6],
    paddingVertical: theme.spacing[3],
    minHeight: 44,
    alignItems: 'center',
    justifyContent: 'center',
  },
  errorBtnLabel: {
    fontFamily: 'Inter-SemiBold',
    fontSize: theme.typography.size.body.size,
    color: theme.colors.paper,
  },
});
