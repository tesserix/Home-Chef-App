import { leaveTo } from '../../lib/navigation';
import { OnboardingHelp } from '../../../../packages/chef-assist/OnboardingHelp';
import type { Draft } from '../../../../packages/chef-assist/onboarding';
// apps/mobile-vendor/app/(onboarding)/kitchen-details.tsx
// Step 2/6 — Kitchen name, cuisine multi-select, description, address.
//
// Indian addresses take state and city from the backend reference data via
// useStates() / useCities(); AU/NZ use a fixed region list and free-text city. The
// PIN field carries an autocomplete that resolves to a full (state, city,
// PIN) triple in one tap.

import { useMemo, useRef, useState as useReactState } from 'react';
import {
  ActivityIndicator,
  Platform,
  Pressable,
  ScrollView,
  StyleSheet,
  Text,
  View,
} from 'react-native';
import { useForm, Controller } from 'react-hook-form';
import { zodResolver } from '@hookform/resolvers/zod';
import { z } from 'zod';
import { router } from 'expo-router';
import { useTranslation } from 'react-i18next';
import * as Location from 'expo-location';
import { MapPin, UtensilsCrossed, FileText, Navigation, CakeSlice, Check } from 'lucide-react-native';
import { Input, OnboardingScaffold, useAlert } from '@homechef/mobile-shared/ui';
import { useToast } from '@homechef/mobile-shared/ui';
import { theme } from '@homechef/mobile-shared/theme';
import { SelectField } from '../../components/SelectField';
import { useVendorOnboardingStore } from '../../store/onboarding-store';
import { useCancelOnboarding } from '../../lib/use-cancel-onboarding';
import { api } from '../../lib/api';
import { getMarket, isValidPostcode, type MarketCode } from '../../lib/market';
import {
  useStates,
  useCities,
  usePostcodeSearch,
  useAddressAutocomplete,
  type State,
  type City,
  type PostcodeSearchResult,
  type AddressSuggestion,
} from '../../hooks/useLocations';

const CUISINE_OPTIONS: Record<MarketCode, string[]> = {
  IN: ['North Indian', 'South Indian', 'Chinese', 'Continental', 'Bakery', 'Snacks', 'Beverages', 'Other'],
  AU: ['Indian', 'Chinese', 'Thai', 'Italian', 'Middle Eastern', 'Bakery', 'Snacks', 'Beverages', 'Other'],
  NZ: ['Indian', 'Chinese', 'Thai', 'Italian', 'Pacific', 'Bakery', 'Snacks', 'Beverages', 'Other'],
};

// A bakery sells configured products (weight, shape, flavour) and gets its own
// customer-facing section; everything else is a kitchen (#1065).
const VERTICALS = [
  { value: 'kitchen', icon: UtensilsCrossed, title: 'onboarding.verticalKitchen', hint: 'onboarding.verticalKitchenHint' },
  { value: 'bakery', icon: CakeSlice, title: 'onboarding.verticalBakery', hint: 'onboarding.verticalBakeryHint' },
] as const;

function buildSchema(country: MarketCode) {
  return z.object({
  vertical: z.enum(['kitchen', 'bakery']),
  sellsBakery: z.boolean(),
  businessName: z.string().min(3, 'onboarding.errBusinessNameMin'),
  specialties: z.array(z.string()),
  cuisines: z.array(z.string()).min(1, 'onboarding.errCuisineMin'),
  description: z
    .string()
    .min(50, 'onboarding.errDescriptionMin')
    .max(500, 'onboarding.errDescriptionMax'),
  addressLine1: z.string().min(3, 'onboarding.errAddressLine1'),
  addressLine2: z.string(),
  city: z.string().min(2, 'onboarding.errCity'),
  state: z.string().min(2, 'onboarding.errState'),
  postalCode: z
    .string()
    .refine((v) => isValidPostcode(v, country), country === 'IN' ? 'onboarding.errPin' : 'onboarding.errPostcode4'),
  });
}

type FormValues = z.infer<ReturnType<typeof buildSchema>>;

export default function KitchenDetailsScreen() {
  const cancelOnboarding = useCancelOnboarding();
  const { showAlert } = useAlert();
  const { t, i18n } = useTranslation();
  const hindi = i18n.language.startsWith("hi");
  const { kitchenDetails, updateKitchenDetails, setStep } = useVendorOnboardingStore();
  const market = getMarket(kitchenDetails.country);
  const isIndia = market.code === 'IN';
  const schema = useMemo(() => buildSchema(market.code), [market.code]);

  const {
    control,
    handleSubmit,
    getValues,
    watch,
    setValue,
    formState: { errors },
  } = useForm<FormValues>({
    resolver: zodResolver(schema),
    // Seed from the persisted draft so editing this step from Review (or
    // resuming after backgrounding) shows the saved values, not a blank form.
    defaultValues: {
      vertical: kitchenDetails.vertical ?? 'kitchen',
      sellsBakery: kitchenDetails.sellsBakery ?? false,
      businessName: kitchenDetails.businessName,
      cuisines: kitchenDetails.cuisines,
      specialties: kitchenDetails.specialties ?? [],
      description: kitchenDetails.description,
      addressLine1: kitchenDetails.addressLine1,
      addressLine2: kitchenDetails.addressLine2,
      city: kitchenDetails.city,
      state: kitchenDetails.state,
      postalCode: kitchenDetails.postalCode,
    },
  });

  const specialties = watch('specialties');
  const [previous, setPrevious] = useReactState<string>();
  const selectedVertical = watch('vertical');
  const alsoBakes = watch('sellsBakery');
  const selectedCuisines = watch('cuisines');
  const descriptionValue = watch('description');
  const selectedStateName = watch('state');
  const selectedCityName = watch('city');

  const states = useStates();
  // Resolve the local state code (e.g. "MH") from the selected state name
  // so we can ask the backend for that state's cities.
  const selectedStateCode = states.data?.find(
    (s) => s.name === selectedStateName,
  )?.code ?? null;
  const cities = useCities(selectedStateCode);

  // Postcode autocomplete is driven by an internal-only query string so
  // the suggestions panel can stay open while the form's postalCode value
  // is empty (until the user picks a result).
  const [postcodeQuery, setPostcodeQuery] = useReactState('');
  const postcodeSearch = usePostcodeSearch(postcodeQuery, isIndia);
  // Photon-backed worldwide autocomplete — runs in parallel with the
  // seeded /postcodes/search so the panel surfaces both kinds of hits
  // simultaneously.
  const addressAutocomplete = useAddressAutocomplete(postcodeQuery, market.code);
  const [showPostcodeSuggestions, setShowPostcodeSuggestions] = useReactState(false);

  // Geolocation auto-fill state — drives the spinner on the CTA.
  const [locating, setLocating] = useReactState(false);
  const { show: showToast } = useToast();

  // R14 — scroll the section with the first invalid field into view.
  const scrollRef = useRef<React.ComponentRef<typeof ScrollView>>(null);
  const identityFieldY = useRef(0);
  const addressFieldY = useRef(0);
  const IDENTITY_FIELDS = new Set(['businessName', 'cuisines', 'description']);

  function toggleCuisine(cuisine: string): void {
    const current = selectedCuisines ?? [];
    if (current.includes(cuisine)) {
      setValue('cuisines', current.filter((c) => c !== cuisine), { shouldValidate: true });
    } else {
      setValue('cuisines', [...current, cuisine], { shouldValidate: true });
    }
  }

  function pickState(s: State): void {
    setValue('state', s.name, { shouldValidate: true });
    // Clear the city when the state changes — the prior selection
    // belongs to a different state and would be misleading.
    setValue('city', '', { shouldValidate: false });
  }

  function pickCity(c: City): void {
    setValue('city', c.name, { shouldValidate: true });
  }

  function pickPostcodeSuggestion(item: {
    code: string;
    cityName: string;
    stateName: string;
  }): void {
    setValue('postalCode', item.code, { shouldValidate: true });
    setValue('city', item.cityName, { shouldValidate: true });
    setValue('state', item.stateName, { shouldValidate: true });
    setPostcodeQuery(item.code);
    setShowPostcodeSuggestions(false);
  }

  // pickAddressSuggestion handles a tap on a Photon-backed row from
  // /locations/autocomplete. The Photon result already includes
  // line1/city/region/postal, but we canonicalize the PIN against our
  // seeded /postcodes/search whenever possible so state + city names
  // match the chip-strip pickers (which only show seeded values).
  async function pickAddressSuggestion(item: AddressSuggestion): Promise<void> {
    if (item.line1) setValue('addressLine1', item.line1, { shouldValidate: true });
    let canonicalized = false;
    if (item.postal && isIndia) {
      try {
        const r = await api.get<{ data: PostcodeSearchResult[] }>(
          `/locations/postcodes/search?q=${encodeURIComponent(item.postal)}`,
        );
        const hit = r.data.data.find((row) => row.code === item.postal);
        if (hit) {
          setValue('postalCode', hit.code, { shouldValidate: true });
          setValue('city', hit.cityName, { shouldValidate: true });
          setValue('state', hit.stateName, { shouldValidate: true });
          setPostcodeQuery(hit.code);
          canonicalized = true;
        }
      } catch {
        // Network blip — fall through to raw Photon values.
      }
    }
    if (!canonicalized) {
      if (item.postal) {
        setValue('postalCode', item.postal, { shouldValidate: true });
        setPostcodeQuery(item.postal);
      }
      if (item.city) setValue('city', item.city, { shouldValidate: true });
      if (item.region) setValue('state', item.region, { shouldValidate: true });
    }
    setShowPostcodeSuggestions(false);
    showToast({ message: t('onboarding.addressFilled'), tone: 'success' });
  }

  // GPS auto-fill. Asks for foreground location permission, reverse-
  // geocodes the device's current position, and best-effort fills every
  // address field so the chef rarely has to type any of them. Manual
  // entry stays available regardless — this is purely additive.
  async function handleUseCurrentLocation(): Promise<void> {
    setLocating(true);
    try {
      const perm = await Location.requestForegroundPermissionsAsync();
      if (perm.status !== 'granted') {
        showToast({
          message: t('onboarding.locationDenied'),
          tone: 'error',
        });
        return;
      }
      const position = await Location.getCurrentPositionAsync({
        accuracy: Location.Accuracy.Balanced,
      });
      const results = await Location.reverseGeocodeAsync({
        latitude: position.coords.latitude,
        longitude: position.coords.longitude,
      });
      const top = results[0];
      if (!top) {
        showToast({
          message: t('onboarding.locationReadFailed'),
          tone: 'error',
        });
        return;
      }
      // The device must be in the country the chef registered the kitchen in.
      if (top.isoCountryCode && top.isoCountryCode !== market.code) {
        showToast({
          message: t('onboarding.outsideKitchenCountry', {
            country: top.country ?? top.isoCountryCode,
            kitchenCountry: market.name,
          }),
          tone: 'error',
        });
        return;
      }

      const line1 = [top.name, top.street].filter(Boolean).join(', ');
      if (line1) setValue('addressLine1', line1, { shouldValidate: true });

      let canonicalized = false;
      if (top.postalCode && isIndia) {
        try {
          const r = await api.get<{ data: PostcodeSearchResult[] }>(
            `/locations/postcodes/search?q=${encodeURIComponent(top.postalCode)}`,
          );
          const hit = r.data.data.find((row) => row.code === top.postalCode);
          if (hit) {
            setValue('postalCode', hit.code, { shouldValidate: true });
            setValue('city', hit.cityName, { shouldValidate: true });
            setValue('state', hit.stateName, { shouldValidate: true });
            setPostcodeQuery(hit.code);
            canonicalized = true;
          }
        } catch {
          // Network hiccup — fall through.
        }
      }

      if (!canonicalized) {
        if (top.postalCode) {
          setValue('postalCode', top.postalCode, { shouldValidate: true });
          setPostcodeQuery(top.postalCode);
        }
        if (top.city) setValue('city', top.city, { shouldValidate: true });
        if (top.region) setValue('state', top.region, { shouldValidate: true });
      }

      showToast({
        message: t('onboarding.addressFilledLocation'),
        tone: 'success',
      });
    } catch (_err) {
      showToast({
        message: t('onboarding.locationLookupFailed'),
        tone: 'error',
      });
    } finally {
      setLocating(false);
    }
  }

  function onSubmit(data: FormValues): void {
    updateKitchenDetails(data);
    setStep(3);
    router.push('/(onboarding)/operations');
  }

  function onInvalid(errs: typeof errors): void {
    const firstKey = Object.keys(errs)[0];
    const y = firstKey && IDENTITY_FIELDS.has(firstKey) ? identityFieldY.current : addressFieldY.current;
    scrollRef.current?.scrollTo({ y: Math.max(0, y - 16), animated: true });
    const firstError = Object.values(errs)[0];
    if (firstError?.message) showAlert(t('onboarding.checkDetails'), t(firstError.message));
  }

  return (
    <OnboardingScaffold
      onCancel={cancelOnboarding}
      onBack={() => {
        updateKitchenDetails(getValues());
        setStep(1);
        leaveTo(router, '/(onboarding)/personal-info');
      }}
      step={2}
      total={7}
      stepName={t('onboarding.stepKitchen')}
      title={t('onboarding.kitchenTitle')}
      subtitle={t('onboarding.kitchenSubtitle')}
      encouragement={t('onboarding.encKitchen')}
      primaryLabel={t('onboarding.continue')}
      onPrimary={handleSubmit(onSubmit, onInvalid)}
      scrollRef={scrollRef}
    >
      {/* ── IDENTITY ──────────────────────────────────────────── */}
      <View style={styles.sectionLabel}>
        <UtensilsCrossed size={12} color={theme.colors.ink.muted} strokeWidth={2} />
        <Text style={styles.sectionLabelText}>{t('onboarding.kitchenIdentity')}</Text>
      </View>

      <View
        style={styles.fieldCard}
        onLayout={(e) => {
          identityFieldY.current = e.nativeEvent.layout.y;
        }}
      >
        {/* What this kitchen sells — drives the bakery configurator (#1065) */}
        <View>
          <Text style={styles.fieldLabel}>{t('onboarding.vertical')}</Text>
          <View style={styles.verticalRow}>
            {VERTICALS.map((v) => {
              const selected = selectedVertical === v.value;
              const Icon = v.icon;
              return (
                <Pressable
                  key={v.value}
                  onPress={() => setValue('vertical', v.value, { shouldValidate: true })}
                  accessibilityRole="radio"
                  accessibilityState={{ selected }}
                  accessibilityLabel={t(v.title)}
                  style={[styles.verticalCard, selected && styles.verticalCardActive]}
                >
                  <Icon
                    size={20}
                    color={selected ? theme.colors.herb.DEFAULT : theme.colors.ink.soft}
                  />
                  <Text style={[styles.verticalTitle, selected && styles.verticalTitleActive]}>
                    {t(v.title)}
                  </Text>
                  <Text style={styles.verticalHint}>
                    {t(v.value === 'kitchen' && !isIndia ? 'onboarding.verticalKitchenHintIntl' : v.hint)}
                  </Text>
                </Pressable>
              );
            })}
          </View>
          {/* One store, both shelves (#1065) — a meals kitchen that also bakes
              gets the cake configurator and shows up in the Bakery section. */}
          {selectedVertical === 'kitchen' ? (
            <Pressable
              onPress={() => setValue('sellsBakery', !alsoBakes, { shouldValidate: true })}
              accessibilityRole="checkbox"
              accessibilityState={{ checked: alsoBakes }}
              accessibilityLabel={t('onboarding.alsoBakes')}
              style={styles.alsoBakesRow}
            >
              <View style={[styles.checkbox, alsoBakes && styles.checkboxOn]}>
                {alsoBakes ? <Check size={13} color={theme.colors.paper} /> : null}
              </View>
              <View style={styles.alsoBakesText}>
                <Text style={styles.alsoBakesTitle}>{t('onboarding.alsoBakes')}</Text>
                <Text style={styles.verticalHint}>{t('onboarding.alsoBakesHint')}</Text>
              </View>
            </Pressable>
          ) : null}
        </View>

        <View style={styles.innerHairline} />

        {/* Business name */}
        <Controller
          control={control}
          name="businessName"
          render={({ field: { onChange, onBlur, value } }) => (
            <Input
              label={t('onboarding.businessName')}
              placeholder={t(isIndia ? 'onboarding.businessNamePlaceholder' : 'onboarding.businessNamePlaceholderIntl')}
              onBlur={onBlur}
              onChangeText={onChange}
              value={value}
              autoCapitalize="words"
              error={errors.businessName?.message ? t(errors.businessName.message) : undefined}
            />
          )}
        />

        <View style={styles.innerHairline} />

        {/* Cuisine chips — outlined pill pattern, ink border active */}
        <View>
          <Text style={styles.fieldLabel}>{t('onboarding.cuisineTypes')}</Text>
          <View style={styles.chipRow}>
            {CUISINE_OPTIONS[market.code].map((cuisine) => {
              const selected = selectedCuisines?.includes(cuisine) ?? false;
              return (
                <Pressable
                  key={cuisine}
                  onPress={() => toggleCuisine(cuisine)}
                  accessibilityRole="button"
                  accessibilityLabel={cuisine}
                  accessibilityState={{ selected }}
                  android_ripple={{
                    color: selected
                      ? `${theme.colors.paper}30`
                      : `${theme.colors.ink.DEFAULT}14`,
                    borderless: false,
                  }}
                >
                  {({ pressed }) => (
                    <View
                      style={[
                        styles.chip,
                        selected && styles.chipActive,
                        pressed && Platform.OS === 'ios' && { opacity: 0.75 },
                      ]}
                    >
                      <Text
                        style={[styles.chipLabel, selected && styles.chipLabelActive]}
                      >
                        {cuisine}
                      </Text>
                    </View>
                  )}
                </Pressable>
              );
            })}
          </View>
          {errors.cuisines?.message ? (
            <Text style={styles.fieldError}>{t(errors.cuisines.message)}</Text>
          ) : null}
        </View>

        <View style={styles.innerHairline} />

        <OnboardingHelp
          input={{ vertical: selectedVertical === 'bakery' ? 'bakery' : alsoBakes ? 'mixed' : 'kitchen', cuisines: selectedCuisines }}
          request={async (body,signal)=>(await api.post<Draft>('/chef/onboarding/assist',body,{signal,timeout:20000})).data}
          label={hindi?'AI से परिचय लिखवाएँ':'Draft with AI'}
          hindi={hindi}
          selected={specialties}
          current={descriptionValue}
          apply={text=>{setPrevious(descriptionValue);setValue('description',text,{shouldValidate:true,shouldDirty:true});}}
          pick={tag=>setValue('specialties',[...specialties,tag],{shouldDirty:true})}
        />
        {!!specialties.length&&<View style={{flexDirection:'row',flexWrap:'wrap',gap:8}}>
          {specialties.map(tag=><Pressable key={tag} accessibilityRole="button" accessibilityLabel={hindi?tag+' हटाएँ':'Remove '+tag} onPress={()=>setValue('specialties',specialties.filter(t=>t!==tag))}><View style={[styles.chip,styles.chipActive]}><Text style={[styles.chipLabel,styles.chipLabelActive]}>{tag} ×</Text></View></Pressable>)}
        </View>}
        {/* Description */}
        <View>
          <Controller
            control={control}
            name="description"
            render={({ field: { onChange, onBlur, value } }) => (
              <Input
                label={t('onboarding.aboutKitchen')}
                placeholder={t('onboarding.aboutKitchenPlaceholder')}
                onBlur={onBlur}
                onChangeText={onChange}
                value={value}
                multiline
                maxLength={500}
                numberOfLines={4}
                inputStyle={styles.textArea}
                error={errors.description?.message ? t(errors.description.message) : undefined}
              />
            )}
          />
          <View style={{flexDirection:'row',gap:18,flexWrap:'wrap'}}>
            {previous!==undefined&&<Pressable accessibilityRole="button" style={{paddingVertical:12}} onPress={()=>{setValue('description',previous,{shouldValidate:true});setPrevious(undefined);}}><Text>{hindi?'पहले जैसा करें':'Undo AI draft'}</Text></Pressable>}
            {!!descriptionValue&&<Pressable accessibilityRole="button" style={{paddingVertical:12}} onPress={()=>{setPrevious(descriptionValue);setValue('description','');}}><Text>{hindi?'हटाएँ':'Clear'}</Text></Pressable>}
            {descriptionValue.trim().length>=50&&<Pressable accessibilityRole="button" style={{paddingVertical:12}} onPress={()=>{updateKitchenDetails({description:descriptionValue,specialties,cuisines:selectedCuisines,vertical:selectedVertical,sellsBakery:alsoBakes});showToast({message:hindi?'सहेजा गया':'Kitchen draft saved',tone:'success'});}}><Text>{hindi?'मसौदा सहेजें':'Save draft'}</Text></Pressable>}
          </View>
          <Text style={styles.charCount}>{(descriptionValue ?? '').length} / 500</Text>
        </View>
      </View>

      {/* ── ADDRESS ───────────────────────────────────────────── */}
      <View style={styles.hairline} />

      <View style={styles.sectionLabel}>
        <MapPin size={12} color={theme.colors.ink.muted} strokeWidth={2} />
        <Text style={styles.sectionLabelText}>{t('onboarding.kitchenAddress')}</Text>
      </View>

      {/* GPS fast-path — ink-filled primary affordance */}
      <Pressable
        onPress={handleUseCurrentLocation}
        disabled={locating}
        accessibilityRole="button"
        accessibilityLabel={t('onboarding.useCurrentLocation')}
        android_ripple={
          locating ? undefined : { color: `${theme.colors.paper}30`, borderless: false }
        }
      >
        {({ pressed }) => (
          <View
            style={[
              styles.locateCta,
              pressed && Platform.OS === 'ios' && { opacity: 0.85 },
              locating && { opacity: 0.7 },
            ]}
          >
            {locating ? (
              <ActivityIndicator size="small" color={theme.colors.paper} />
            ) : (
              <Navigation size={16} color={theme.colors.paper} strokeWidth={2.2} />
            )}
            <Text style={styles.locateCtaLabel}>
              {locating ? t('onboarding.findingAddress') : t('onboarding.useCurrentLocation')}
            </Text>
          </View>
        )}
      </Pressable>

      {/* Search field */}
      <View style={styles.searchWrap}>
        <Input
          label=""
          placeholder={t(isIndia ? 'onboarding.searchAddressPlaceholder' : 'onboarding.searchAddressPlaceholderIntl')}
          value={postcodeQuery}
          onChangeText={(text) => {
            setPostcodeQuery(text);
            setShowPostcodeSuggestions(true);
          }}
          onFocus={() => setShowPostcodeSuggestions(true)}
          onBlur={() => {
            setTimeout(() => setShowPostcodeSuggestions(false), 150);
          }}
          autoCapitalize="words"
          maxLength={60}
        />
        {showPostcodeSuggestions && postcodeQuery.trim().length >= 2 ? (
          <View style={styles.suggestionsPanel}>
            {postcodeSearch.isLoading || addressAutocomplete.isLoading ? (
              <View style={styles.suggestionLoader}>
                <ActivityIndicator size="small" color={theme.colors.ink.muted} />
              </View>
            ) : (
              <>
                {(postcodeSearch.data ?? []).map((item) => (
                  <Pressable
                    key={`pin-${item.code}`}
                    onPress={() => pickPostcodeSuggestion(item)}
                    accessibilityRole="button"
                    accessibilityLabel={`${item.code}, ${item.areaName}, ${item.cityName}, ${item.stateName}`}
                    android_ripple={{ color: `${theme.colors.ink.DEFAULT}0F`, borderless: false }}
                  >
                    {({ pressed }) => (
                      <View
                        style={[
                          styles.suggestionRow,
                          pressed && Platform.OS === 'ios' && { backgroundColor: theme.colors.bone },
                        ]}
                      >
                        <Text style={styles.suggestionCode}>{item.code}</Text>
                        <Text style={styles.suggestionMeta} numberOfLines={1}>
                          {item.areaName} · {item.cityName}, {item.stateName}
                        </Text>
                      </View>
                    )}
                  </Pressable>
                ))}

                {(addressAutocomplete.data ?? []).map((item, idx) => (
                  <Pressable
                    key={`osm-${idx}-${item.description}`}
                    onPress={() => { void pickAddressSuggestion(item); }}
                    accessibilityRole="button"
                    accessibilityLabel={item.description}
                    android_ripple={{ color: `${theme.colors.ink.DEFAULT}0F`, borderless: false }}
                  >
                    {({ pressed }) => (
                      <View
                        style={[
                          styles.suggestionRow,
                          pressed && Platform.OS === 'ios' && { backgroundColor: theme.colors.bone },
                        ]}
                      >
                        <MapPin size={16} color={theme.colors.ink.DEFAULT} strokeWidth={2.2} />
                        <Text style={styles.suggestionMeta} numberOfLines={2}>
                          {item.description}
                        </Text>
                      </View>
                    )}
                  </Pressable>
                ))}

                {(postcodeSearch.data?.length ?? 0) === 0 &&
                (addressAutocomplete.data?.length ?? 0) === 0 ? (
                  <Text style={styles.suggestionEmpty}>
                    {postcodeQuery.trim().length < 3
                      ? t('onboarding.typeMinChars')
                      : t('onboarding.noMatch')}
                  </Text>
                ) : null}
              </>
            )}
          </View>
        ) : null}
      </View>

      {/* Manual address fields grouped in a card */}
      <View
        style={styles.fieldCard}
        onLayout={(e) => {
          addressFieldY.current = e.nativeEvent.layout.y;
        }}
      >
        <Controller
          control={control}
          name="addressLine1"
          render={({ field: { onChange, onBlur, value } }) => (
            <Input
              label={t('onboarding.addressLine1')}
              placeholder={t('onboarding.addressLine1Placeholder')}
              onBlur={onBlur}
              onChangeText={onChange}
              value={value}
              autoCapitalize="words"
              error={errors.addressLine1?.message ? t(errors.addressLine1.message) : undefined}
            />
          )}
        />

        <View style={styles.innerHairline} />

        <Controller
          control={control}
          name="addressLine2"
          render={({ field: { onChange, onBlur, value } }) => (
            <Input
              label={t('onboarding.addressLine2')}
              placeholder={t('onboarding.addressLine2Placeholder')}
              onBlur={onBlur}
              onChangeText={onChange}
              value={value ?? ''}
              autoCapitalize="words"
            />
          )}
        />

        <View style={styles.innerHairline} />

        {/* State and city are dropdowns, not chip strips: 36 states never fit a
            strip, and the one already picked was rarely among the two shown. */}
        <SelectField
          label={isIndia ? t('onboarding.state') : t(`onboarding.region${market.code}`)}
          value={selectedStateName}
          options={market.regions ?? (states.data ?? []).map((s) => s.name)}
          onChange={(name) => {
            if (!isIndia) {
              setValue('state', name, { shouldValidate: true });
              return;
            }
            const picked = states.data?.find((s) => s.name === name);
            if (picked) pickState(picked);
          }}
          placeholder={t('onboarding.statePlaceholder')}
          loading={isIndia && states.isLoading}
          error={errors.state?.message ? t(errors.state.message) : undefined}
          hasBorderBottom={false}
        />

        <View style={styles.innerHairline} />

        {isIndia ? (
        <SelectField
          label={t('onboarding.city')}
          value={selectedCityName}
          options={(cities.data ?? []).map((c) => c.name)}
          onChange={(name) => {
            const picked = cities.data?.find((c) => c.name === name);
            if (picked) pickCity(picked);
          }}
          placeholder={
            selectedStateCode
              ? t('onboarding.cityPlaceholderState')
              : t('onboarding.cityPlaceholderNoState')
          }
          loading={!!selectedStateCode && cities.isLoading}
          error={errors.city?.message ? t(errors.city.message) : undefined}
          hasBorderBottom={false}
        />
        ) : (
          <Controller
            control={control}
            name="city"
            render={({ field: { onChange, onBlur, value } }) => (
              <Input
                label={t('onboarding.cityOrSuburb')}
                onBlur={onBlur}
                onChangeText={onChange}
                value={value}
                autoCapitalize="words"
                error={errors.city?.message ? t(errors.city.message) : undefined}
              />
            )}
          />
        )}

        <View style={styles.innerHairline} />

        {/* PIN code */}
        <Controller
          control={control}
          name="postalCode"
          render={({ field: { onChange, onBlur, value } }) => (
            <Input
              label={isIndia ? t('onboarding.pinCode') : t('onboarding.postcode')}
              placeholder={isIndia ? t('onboarding.pinPlaceholder') : t('onboarding.postcodePlaceholder')}
              onBlur={onBlur}
              onChangeText={onChange}
              value={value}
              keyboardType="number-pad"
              maxLength={market.postcodeLength}
              error={errors.postalCode?.message ? t(errors.postalCode.message) : undefined}
            />
          )}
        />
      </View>

      <View style={styles.bottomSpacer} />
    </OnboardingScaffold>
  );
}

const styles = StyleSheet.create({
  // Section label row: small icon + caps text
  sectionLabel: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: theme.spacing[1],
    marginBottom: theme.spacing[2],
    marginTop: theme.spacing[1],
  },
  sectionLabelText: {
    fontFamily: 'Inter-SemiBold',
    fontSize: 10,
    letterSpacing: 1.2,
    color: theme.colors.ink.muted,
  },

  // Hairline separator between sections
  hairline: {
    height: StyleSheet.hairlineWidth,
    backgroundColor: theme.colors.mist.DEFAULT,
    marginVertical: theme.spacing[4],
  },

  // Inner hairline between fields inside a card
  innerHairline: {
    height: StyleSheet.hairlineWidth,
    backgroundColor: theme.colors.mist.DEFAULT,
    marginVertical: theme.spacing[3],
  },

  // Grouped card — hairline border, no shadow
  fieldCard: {
    borderWidth: StyleSheet.hairlineWidth,
    borderColor: theme.colors.mist.DEFAULT,
    borderRadius: theme.radius.DEFAULT,
    padding: theme.spacing[4],
    backgroundColor: theme.colors.paper,
  },

  fieldLabel: {
    fontFamily: 'Inter-Medium',
    fontSize: theme.typography.size.label.size,
    color: theme.colors.ink.soft,
    marginBottom: theme.spacing[2],
  },

  fieldError: {
    fontFamily: 'Inter',
    fontSize: theme.typography.size.caption.size,
    color: theme.colors.destructive.DEFAULT,
    marginTop: theme.spacing[1],
  },

  // Cuisine chips
  chipRow: {
    flexDirection: 'row',
    flexWrap: 'wrap',
    gap: theme.spacing[2],
  },

  chip: {
    borderWidth: 1,
    borderColor: theme.colors.mist.strong,
    borderRadius: theme.radius.full,
    paddingHorizontal: theme.spacing[3],
    paddingVertical: theme.spacing[1],
    minHeight: theme.touchTarget.vendor,
    alignItems: 'center',
    justifyContent: 'center',
  },

  chipActive: {
    borderColor: theme.colors.ink.DEFAULT,
    backgroundColor: theme.colors.ink.DEFAULT,
  },

  chipLabel: {
    fontFamily: 'Inter',
    fontSize: theme.typography.size.bodySm.size,
    color: theme.colors.ink.soft,
  },

  chipLabelActive: {
    fontFamily: 'Inter-Medium',
    color: theme.colors.paper,
  },

  textArea: {
    minHeight: 100,
    textAlignVertical: 'top',
  },

  charCount: {
    fontFamily: 'Inter',
    fontSize: theme.typography.size.caption.size,
    color: theme.colors.ink.muted,
    textAlign: 'right',
    marginTop: theme.spacing[1],
  },

  // GPS CTA — ink-filled primary affordance
  locateCta: {
    flexDirection: 'row',
    alignItems: 'center',
    justifyContent: 'center',
    gap: theme.spacing[2],
    paddingHorizontal: theme.spacing[4],
    paddingVertical: theme.spacing[3],
    minHeight: theme.touchTarget.vendor,
    borderRadius: theme.radius.md,
    backgroundColor: theme.colors.ink.DEFAULT,
    marginBottom: theme.spacing[2],
  },
  locateCtaLabel: {
    fontFamily: 'Inter-SemiBold',
    fontSize: theme.typography.size.body.size,
    color: theme.colors.paper,
    letterSpacing: 0.2,
  },

  alsoBakesRow: {
    flexDirection: 'row',
    alignItems: 'flex-start',
    gap: 10,
    marginTop: 12,
    minHeight: 44,
  },
  alsoBakesText: { flex: 1 },
  alsoBakesTitle: {
    fontFamily: 'Inter-Medium',
    fontSize: 14,
    color: theme.colors.ink.DEFAULT,
  },
  checkbox: {
    width: 20,
    height: 20,
    marginTop: 2,
    borderRadius: 6,
    borderWidth: 1,
    borderColor: theme.colors.mist.DEFAULT,
    alignItems: 'center',
    justifyContent: 'center',
  },
  checkboxOn: {
    borderColor: theme.colors.herb.DEFAULT,
    backgroundColor: theme.colors.herb.DEFAULT,
  },
  verticalRow: {
    flexDirection: 'row',
    gap: theme.spacing[3],
  },
  verticalCard: {
    flex: 1,
    gap: theme.spacing[1],
    padding: theme.spacing[3],
    borderRadius: theme.radius.md,
    borderWidth: 1,
    borderColor: theme.colors.mist.strong,
    backgroundColor: theme.colors.paper,
    minHeight: 96,
  },
  verticalCardActive: {
    borderColor: theme.colors.herb.DEFAULT,
    backgroundColor: theme.colors.herb.tint,
  },
  verticalTitle: {
    fontFamily: 'Inter-SemiBold',
    fontSize: theme.typography.size.body.size,
    color: theme.colors.ink.DEFAULT,
  },
  verticalTitleActive: {
    color: theme.colors.herb.soft,
  },
  verticalHint: {
    fontFamily: 'Inter-Regular',
    fontSize: theme.typography.size.caption.size,
    color: theme.colors.ink.soft,
    lineHeight: 16,
  },

  searchWrap: {
    marginBottom: theme.spacing[3],
  },

  // Address suggestions panel
  suggestionsPanel: {
    borderWidth: 1,
    borderColor: theme.colors.mist.DEFAULT,
    borderRadius: theme.radius.md,
    backgroundColor: theme.colors.paper,
    overflow: 'hidden',
    marginTop: theme.spacing[1],
  },
  suggestionRow: {
    paddingHorizontal: theme.spacing[3],
    paddingVertical: theme.spacing[3],
    borderBottomWidth: StyleSheet.hairlineWidth,
    borderBottomColor: theme.colors.mist.DEFAULT,
    flexDirection: 'row',
    alignItems: 'center',
    gap: theme.spacing[3],
  },
  suggestionCode: {
    fontFamily: 'Geist-Bold',
    fontSize: theme.typography.size.body.size,
    color: theme.colors.ink.DEFAULT,
    fontVariant: ['tabular-nums'],
  },
  suggestionMeta: {
    flex: 1,
    fontFamily: 'Inter',
    fontSize: theme.typography.size.bodySm.size,
    color: theme.colors.ink.soft,
  },
  suggestionLoader: {
    paddingVertical: theme.spacing[4],
    alignItems: 'center',
  },
  suggestionEmpty: {
    paddingHorizontal: theme.spacing[3],
    paddingVertical: theme.spacing[3],
    fontFamily: 'Inter',
    fontSize: theme.typography.size.bodySm.size,
    color: theme.colors.ink.muted,
  },

  bottomSpacer: {
    height: theme.spacing[4],
  },
});
