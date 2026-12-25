import { locateAddress } from '@homechef/mobile-shared/onboarding';
import { useEffect, useRef, useState } from 'react';
import {
  View,
  Text,
  TextInput,
  Pressable,
  Platform,
  ScrollView,
  ActivityIndicator,
  Keyboard,
} from 'react-native';
import { KeyboardAvoidingView } from 'react-native-keyboard-controller';
import { KeyboardAwareScrollView } from '@homechef/mobile-shared/ui';
import type { FieldErrors } from 'react-hook-form';
import type { MutableRefObject, RefObject } from 'react';
import { SafeAreaView } from 'react-native-safe-area-context';
import { useForm, Controller } from 'react-hook-form';
import { zodResolver } from '@hookform/resolvers/zod';
import { z } from 'zod';
import { addressSchema as schema } from '../../lib/address';
import { AddressCountrySelect } from '../../components/address/AddressCountrySelect';
import { router } from 'expo-router';
import { Search, MapPin } from 'lucide-react-native';
import { customerColors } from '@homechef/mobile-shared/theme';
import { useAddressAutocomplete, type AddressSuggestion } from '../../hooks/useLocations';
import { AddressLabelSelect } from '../../components/address/AddressLabelSelect';
import { useCustomerOnboardingStore } from '../../store/onboarding-store';
import { useCancelOnboarding } from '../../lib/use-cancel-onboarding';

type AddressForm = z.infer<typeof schema>;

// Android ripple tints — translucent tokens derived from existing colours,
// never a new literal colour (matches the ChefCard `withAlpha` convention).
const ROW_RIPPLE = `${customerColors.charcoal.DEFAULT}14`;
const CTA_RIPPLE = `${customerColors.canvas}33`;

type OnboardingAddressField =
  'search' | 'addressLine2' | 'addressLine1' | 'city' | 'state' | 'pincode';

// 2px coral focus ring (falls back to the destructive border on error),
// matching the Input primitive's focus treatment (Task 1).
function fieldBorderStyle(hasError: boolean, isFocused: boolean) {
  if (hasError) {
    return { borderWidth: 1.5, borderColor: customerColors.destructive.DEFAULT };
  }
  if (isFocused) {
    return { borderWidth: 2, borderColor: customerColors.coral.DEFAULT };
  }
  return { borderWidth: 0, borderColor: 'transparent' };
}

export default function AddressScreen() {
  const cancelOnboarding = useCancelOnboarding();
  const draft = useCustomerOnboardingStore();
  const [focusedField, setFocusedField] = useState<OnboardingAddressField | null>(null);

  // R14 — scroll to + focus the first invalid field on a failed submit,
  // instead of leaving an already-scrolled-away user staring at nothing
  // happening. One Y-offset + input ref per validated field, in field order.
  const scrollRef = useRef<React.ComponentRef<typeof ScrollView>>(null);
  const addressLine1Y = useRef(0);
  const cityY = useRef(0);
  const stateY = useRef(0);
  const pincodeY = useRef(0);
  const addressLine1Ref = useRef<React.ComponentRef<typeof TextInput>>(null);
  const cityRef = useRef<React.ComponentRef<typeof TextInput>>(null);
  const stateRef = useRef<React.ComponentRef<typeof TextInput>>(null);
  const pincodeRef = useRef<React.ComponentRef<typeof TextInput>>(null);

  function onInvalid(errs: FieldErrors<AddressForm>) {
    if (errs.label) { scrollRef.current?.scrollTo({ y: 0, animated: true }); return; }
    const order: {
      key: keyof AddressForm;
      y: MutableRefObject<number>;
      input: RefObject<React.ComponentRef<typeof TextInput> | null>;
    }[] = [
      { key: 'addressLine1', y: addressLine1Y, input: addressLine1Ref },
      { key: 'city', y: cityY, input: cityRef },
      { key: 'state', y: stateY, input: stateRef },
      { key: 'pincode', y: pincodeY, input: pincodeRef },
    ];
    const first = order.find((f) => errs[f.key]);
    if (!first) return;
    scrollRef.current?.scrollTo({ y: Math.max(0, first.y.current - 16), animated: true });
    setTimeout(() => first.input.current?.focus(), 320);
  }

  const {
    control,
    handleSubmit,
    setValue,
    watch,
    formState: { errors },
  } = useForm<AddressForm>({
    resolver: zodResolver(schema),
    // Seed from the saved draft so navigating back to this step (or resuming
    // after the app was backgrounded) shows the entered address, not a blank.
    defaultValues: {
      label: draft.label === 'Work' ? 'Office' : draft.label,
      addressLine2: draft.addressLine2,
      addressLine1: draft.addressLine1,
      city: draft.city,
      state: draft.state,
      pincode: draft.pincode,
      country: draft.country,
    },
  });

  // Address autocomplete (Photon/OpenStreetMap via the backend). The search
  // box is a shortcut — it fills the fields below, which stay editable.
  const [addressQuery, setAddressQuery] = useState('');
  const [showSuggestions, setShowSuggestions] = useState(false);
  const { data: suggestions = [], isFetching: isSearching } = useAddressAutocomplete(
    addressQuery,
    watch('country'),
  );

  // Geocoded coordinates from the picked suggestion. Persisted on the address
  // so the server can run delivery-zone checks + live 3PL quotes. Cleared when
  // the user manually edits the street line (the geocode would be stale), in
  // which case the server falls back to a flat delivery fee.
  const [coords, setCoords] = useState<{ lat: number; lon: number } | null>(
    draft.latitude != null && draft.longitude != null
      ? { lat: draft.latitude, lon: draft.longitude }
      : null,
  );

  const [locating, setLocating] = useState(false);
  const [locationHint, setLocationHint] = useState('');
  const lookup = useRef(0);
  async function fillAddress(request: boolean) {
    const current = ++lookup.current;
    setLocating(true);
    try {
      const place = await import('expo-location')
        .then((location) => locateAddress(location, request))
        .catch(() => null);
      if (current !== lookup.current) return;
      if (!place) {
        if (request) setLocationHint('Location unavailable. Search or enter your address below.');
        return;
      }
      if (!request && place.country !== draft.country) return;
      setValue('country', place.country);
      setValue('addressLine1', place.street);
      setValue('city', place.city);
      setValue('state', place.state);
      setValue('pincode', place.postcode);
      setCoords(place.street ? { lat: place.latitude, lon: place.longitude } : null);
      setLocationHint('Check the address and add your unit number if needed.');
    } finally {
      if (current === lookup.current) setLocating(false);
    }
  }
  useEffect(() => {
    if (!draft.addressLine1 && !draft.city && !draft.pincode) void fillAddress(false);
    return () => {
      lookup.current++;
    };
  }, []);
  function manualEntry() {
    lookup.current++;
    setLocating(false);
    setLocationHint('');
  }
  function pickSuggestion(s: AddressSuggestion): void {
    manualEntry();
    setValue('country', (s.country ?? '').toUpperCase() as AddressForm['country'], {
      shouldValidate: true,
    });
    setValue('addressLine1', s.line1 || s.description, { shouldValidate: true });
    if (s.city) setValue('city', s.city, { shouldValidate: true });
    if (s.region) setValue('state', s.region, { shouldValidate: true });
    if (s.postal) setValue('pincode', s.postal, { shouldValidate: true });
    setCoords(
      typeof s.lat === 'number' && typeof s.lon === 'number' ? { lat: s.lat, lon: s.lon } : null,
    );
    setAddressQuery('');
    setShowSuggestions(false);
    Keyboard.dismiss();
  }

  const onSubmit = (data: AddressForm) => {
    draft.update({
      label: data.label,
      addressLine1: data.addressLine1,
      addressLine2: data.addressLine2 ?? '',
      city: data.city,
      state: data.state,
      pincode: data.pincode,
      country: data.country,
      latitude: coords ? coords.lat : null,
      longitude: coords ? coords.lon : null,
    });
    router.push('/(onboarding)/preferences');
  };

  return (
    <SafeAreaView className="flex-1 bg-canvas" edges={['top', 'left', 'right']}>
      <KeyboardAvoidingView
        className="flex-1"
        behavior="padding"
      >
        <KeyboardAwareScrollView
          ref={scrollRef}
          className="flex-1"
          contentContainerStyle={{ padding: 24, paddingTop: 40 }}
          keyboardShouldPersistTaps="handled"
        >
          {/* ── Step progress ── */}
          <View className="mb-2 flex-row items-center justify-between">
            <Text className="text-[13px] text-charcoal-soft">Step 2 of 3</Text>
            <Pressable
              onPress={cancelOnboarding}
              hitSlop={12}
              accessibilityRole="button"
              accessibilityLabel="Cancel onboarding"
            >
              <Text className="text-[13px] font-medium text-charcoal-soft">Cancel</Text>
            </Pressable>
          </View>
          <View className="h-1 bg-hairline rounded-full mb-8 overflow-hidden">
            <View className="h-1 bg-coral rounded-full" style={{ width: '66%' }} />
          </View>

          {/* ── Heading ── */}
          <Text className="text-[26px] font-bold text-charcoal tracking-tight font-display mb-2">
            Your delivery address
          </Text>
          <Text className="text-[15px] text-charcoal-soft mb-6">
            This will be your default delivery address.
          </Text>

          {/* ── Label selector — Home / Office / Other ── */}
          <View className="mb-5">
            <Controller
              control={control}
              name="label"
              render={({ field: { onChange, value } }) => (
                <AddressLabelSelect value={value} onChange={onChange} />
              )}
            />
            {errors.label && <Text accessibilityRole="alert" className="text-xs text-destructive">{errors.label.message}</Text>}
          </View>

          <Pressable
            accessibilityRole="button"
            disabled={locating}
            onPress={() => void fillAddress(true)}
            className="mb-4 py-3"
          >
            <Text className="font-semibold text-coral">
              {locating ? 'Finding your address…' : 'Use my current location'}
            </Text>
          </Pressable>
          {locationHint ? <Text className="mb-3 text-charcoal-soft">{locationHint}</Text> : null}
          <Controller
            control={control}
            name="country"
            render={({ field: { value, onChange } }) => (
              <AddressCountrySelect
                value={value}
                onChange={(country) => {
                  manualEntry();
                  onChange(country);
                  setValue('pincode', '', { shouldValidate: false });
                  setCoords(null);
                }}
              />
            )}
          />
          {errors.country && (
            <Text className="text-xs text-destructive mb-3">
              Choose India, Australia or New Zealand.
            </Text>
          )}
          {/* ── Address autocomplete (Photon/OpenStreetMap) ── */}
          {/* A search shortcut that fills the fields below; they stay editable. */}
          <View
            className="flex-row items-center bg-surface-soft rounded-lg px-4 mb-2 gap-2"
            style={fieldBorderStyle(false, focusedField === 'search')}
          >
            <Search size={18} color={customerColors.charcoal.soft} />
            <TextInput
              className="flex-1 h-12 text-base text-charcoal"
              placeholder="Search for your address"
              placeholderTextColor={customerColors.charcoal.soft}
              value={addressQuery}
              onChangeText={(t) => {
                setAddressQuery(t);
                setShowSuggestions(true);
              }}
              onFocus={() => {
                manualEntry();
                setFocusedField('search');
              }}
              onBlur={() => setFocusedField(null)}
              autoCapitalize="words"
              autoCorrect={false}
              returnKeyType="search"
              accessibilityLabel="Search for your address"
            />
            {isSearching ? (
              <ActivityIndicator size="small" color={customerColors.coral.DEFAULT} />
            ) : null}
          </View>

          {showSuggestions && suggestions.length > 0 ? (
            <View className="bg-surface border border-hairline rounded-lg mb-4 overflow-hidden">
              {suggestions.map((s, i) => (
                <Pressable
                  key={`${s.description}-${i}`}
                  onPress={() => pickSuggestion(s)}
                  accessibilityRole="button"
                  accessibilityLabel={`Use address ${s.description}`}
                  android_ripple={{ color: ROW_RIPPLE, borderless: false }}
                >
                  {({ pressed }) => (
                    <View
                      className={`flex-row items-start gap-3 px-4 py-3 min-h-[44px] ${
                        pressed && Platform.OS === 'ios' ? 'bg-surface-soft' : ''
                      } ${i < suggestions.length - 1 ? 'border-b border-hairline' : ''}`}
                    >
                      <MapPin
                        size={18}
                        color={customerColors.charcoal.soft}
                        style={{ marginTop: 2 }}
                      />
                      <Text className="flex-1 text-sm text-charcoal leading-5" numberOfLines={2}>
                        {s.description}
                      </Text>
                    </View>
                  )}
                </Pressable>
              ))}
            </View>
          ) : null}

          {/* ── Flat / House / Floor (user-typed; autocomplete won't fill this) ── */}
          <Text className="text-sm font-medium text-charcoal mb-1">Flat / House / Floor no.</Text>
          <Controller
            control={control}
            name="addressLine2"
            render={({ field: { onChange, onBlur, value } }) => (
              <TextInput
                className="h-12 bg-surface-soft rounded-lg px-4 text-base text-charcoal mb-4"
                style={fieldBorderStyle(false, focusedField === 'addressLine2')}
                placeholder="e.g. Flat 402, B-Wing"
                placeholderTextColor={customerColors.charcoal.soft}
                onFocus={() => {
                  manualEntry();
                  setFocusedField('addressLine2');
                }}
                onBlur={() => {
                  setFocusedField(null);
                  onBlur();
                }}
                onChangeText={onChange}
                value={value}
                autoCapitalize="words"
                returnKeyType="next"
                accessibilityLabel="Flat, house or floor number"
              />
            )}
          />

          {/* ── Address Line 1 (building / society / area — autocompleted) ── */}
          <View
            onLayout={(e) => {
              addressLine1Y.current = e.nativeEvent.layout.y;
            }}
          >
            <Text className="text-sm font-medium text-charcoal mb-1">
              Building / Society / Area
            </Text>
            <Controller
              control={control}
              name="addressLine1"
              render={({ field: { onChange, onBlur, value } }) => (
                <TextInput
                  ref={addressLine1Ref}
                  className="h-12 bg-surface-soft rounded-lg px-4 text-base text-charcoal mb-1"
                  style={fieldBorderStyle(
                    Boolean(errors.addressLine1),
                    focusedField === 'addressLine1',
                  )}
                  placeholder="House no., street, area"
                  placeholderTextColor={customerColors.charcoal.soft}
                  onFocus={() => {
                    manualEntry();
                    setFocusedField('addressLine1');
                  }}
                  onBlur={() => {
                    setFocusedField(null);
                    onBlur();
                  }}
                  onChangeText={(t) => {
                    // Manual edit invalidates the picked-suggestion geocode.
                    // (pickSuggestion uses setValue, which doesn't fire this.)
                    onChange(t);
                    setCoords(null);
                  }}
                  value={value}
                  autoCapitalize="words"
                  returnKeyType="next"
                  accessibilityLabel="Address line 1"
                />
              )}
            />
            {errors.addressLine1 ? (
              <Text className="text-xs text-destructive mb-3">{errors.addressLine1.message}</Text>
            ) : (
              <View className="mb-4" />
            )}
          </View>

          {/* ── City ── */}
          <View
            onLayout={(e) => {
              cityY.current = e.nativeEvent.layout.y;
            }}
          >
            <Text className="text-sm font-medium text-charcoal mb-1">City</Text>
            <Controller
              control={control}
              name="city"
              render={({ field: { onChange, onBlur, value } }) => (
                <TextInput
                  ref={cityRef}
                  className="h-12 bg-surface-soft rounded-lg px-4 text-base text-charcoal mb-1"
                  style={fieldBorderStyle(Boolean(errors.city), focusedField === 'city')}
                  placeholder="Enter your city"
                  placeholderTextColor={customerColors.charcoal.soft}
                  onFocus={() => {
                    manualEntry();
                    setFocusedField('city');
                  }}
                  onBlur={() => {
                    setFocusedField(null);
                    onBlur();
                  }}
                  onChangeText={(text) => {
                    setCoords(null);
                    onChange(text);
                  }}
                  value={value}
                  autoCapitalize="words"
                  returnKeyType="next"
                  accessibilityLabel="City"
                />
              )}
            />
            {errors.city ? (
              <Text className="text-xs text-destructive mb-3">{errors.city.message}</Text>
            ) : (
              <View className="mb-4" />
            )}
          </View>

          {/* ── State ── */}
          <View
            onLayout={(e) => {
              stateY.current = e.nativeEvent.layout.y;
            }}
          >
            <Text className="text-sm font-medium text-charcoal mb-1">State</Text>
            <Controller
              control={control}
              name="state"
              render={({ field: { onChange, onBlur, value } }) => (
                <TextInput
                  ref={stateRef}
                  className="h-12 bg-surface-soft rounded-lg px-4 text-base text-charcoal mb-1"
                  style={fieldBorderStyle(Boolean(errors.state), focusedField === 'state')}
                  placeholder="Enter your state"
                  placeholderTextColor={customerColors.charcoal.soft}
                  onFocus={() => {
                    manualEntry();
                    setFocusedField('state');
                  }}
                  onBlur={() => {
                    setFocusedField(null);
                    onBlur();
                  }}
                  onChangeText={(text) => {
                    setCoords(null);
                    onChange(text);
                  }}
                  value={value}
                  autoCapitalize="words"
                  returnKeyType="next"
                  accessibilityLabel="State"
                />
              )}
            />
            {errors.state ? (
              <Text className="text-xs text-destructive mb-3">{errors.state.message}</Text>
            ) : (
              <View className="mb-4" />
            )}
          </View>

          {/* ── Pincode ── */}
          <View
            onLayout={(e) => {
              pincodeY.current = e.nativeEvent.layout.y;
            }}
          >
            <Text className="text-sm font-medium text-charcoal mb-1">
              {watch('country') === 'IN' ? 'Pincode' : 'Postcode'}
            </Text>
            <Controller
              control={control}
              name="pincode"
              render={({ field: { onChange, onBlur, value } }) => (
                <TextInput
                  ref={pincodeRef}
                  className="h-12 bg-surface-soft rounded-lg px-4 text-base text-charcoal mb-1"
                  style={fieldBorderStyle(Boolean(errors.pincode), focusedField === 'pincode')}
                  placeholder={watch('country') === 'IN' ? '6-digit pincode' : '4-digit postcode'}
                  placeholderTextColor={customerColors.charcoal.soft}
                  onFocus={() => {
                    manualEntry();
                    setFocusedField('pincode');
                  }}
                  onBlur={() => {
                    setFocusedField(null);
                    onBlur();
                  }}
                  onChangeText={(text) => {
                    setCoords(null);
                    onChange(text);
                  }}
                  value={value}
                  keyboardType="numeric"
                  maxLength={watch('country') === 'IN' ? 6 : 4}
                  returnKeyType="done"
                  accessibilityLabel={watch('country') === 'IN' ? 'Pincode' : 'Postcode'}
                />
              )}
            />
            {errors.pincode ? (
              <Text className="text-xs text-destructive mb-3">{errors.pincode.message}</Text>
            ) : (
              <View className="mb-4" />
            )}
          </View>

          {/* ── Primary CTA ── */}
          {/* iOS Pressable pattern: visual styles on inner View */}
          <Pressable
            onPress={() => void handleSubmit(onSubmit, onInvalid)()}
            accessibilityRole="button"
            accessibilityLabel="Continue to preferences"
            android_ripple={{ color: CTA_RIPPLE, borderless: false }}
          >
            {({ pressed }) => (
              <View
                className={`rounded-lg min-h-[52px] items-center justify-center mt-4 ${
                  pressed ? 'opacity-90' : ''
                } bg-coral`}
              >
                <Text className="text-canvas font-semibold text-base">Continue</Text>
              </View>
            )}
          </Pressable>
        </KeyboardAwareScrollView>
      </KeyboardAvoidingView>
    </SafeAreaView>
  );
}
