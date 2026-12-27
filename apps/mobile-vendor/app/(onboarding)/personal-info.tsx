import { AssistedSetup } from "../../components/vendor/AssistedSetup";
import { SignInSummary, useSignInProfile } from '@homechef/mobile-shared/sign-in-profile';
import { deviceMarket, locateAddress, nationalPhone } from '@homechef/mobile-shared/onboarding';
import { useEffect, useMemo, useRef } from 'react';
import { Pressable, ScrollView, StyleSheet, Text, View } from 'react-native';
import { useForm, Controller } from 'react-hook-form';
import { zodResolver } from '@hookform/resolvers/zod';
import { z } from 'zod';
import { router } from 'expo-router';
import { useTranslation } from 'react-i18next';
import { User, Phone, Globe } from 'lucide-react-native';
import { Input, OnboardingScaffold, useAlert } from '@homechef/mobile-shared/ui';
import { theme } from '@homechef/mobile-shared/theme';
import { getPhoneRule, isValidPhone } from '@homechef/mobile-shared/utils';
import { api } from '../../lib/api';
import { useAuthStore } from '../../store/auth-store';
import { useVendorOnboardingStore } from '../../store/onboarding-store';
import { useCancelOnboarding } from '../../lib/use-cancel-onboarding';
import { MARKET_CODES, getMarket, type MarketCode } from '../../lib/market';

function buildSchema(country: MarketCode) {
  return z.object({
    fullName: z.string().min(2, 'onboarding.errFullNameMin'),
    phone: z.string().refine((v) => isValidPhone(v, country), `onboarding.errPhone${country}`),
    email: z.string().email('onboarding.errEmail'),
  });
}

type FormValues = z.infer<ReturnType<typeof buildSchema>>;

export default function PersonalInfoScreen() {
  const cancelOnboarding = useCancelOnboarding();
  const { showAlert } = useAlert();
  const { t } = useTranslation();
  const profile = useSignInProfile(api);
  const { user } = useAuthStore();
  const { personalInfo, updatePersonalInfo, kitchenDetails, updateKitchenDetails, setStep } =
    useVendorOnboardingStore();
  const country = kitchenDetails.country ?? deviceMarket();
  const countryChosen = useRef(false);
  useEffect(() => {
    if (personalInfo.phone || kitchenDetails.city || kitchenDetails.state) return;
    let active = true;
    if (!kitchenDetails.countryChosen) {
      updateKitchenDetails({ country: deviceMarket() });
      void import('expo-location')
        .then((location) => locateAddress(location))
        .then((place) => {
          if (active && place && !countryChosen.current && !getValues('phone'))
            updateKitchenDetails({ country: place.country });
        })
        .catch(() => {});
    }
    return () => {
      active = false;
    };
  }, []);
  const phoneRule = getPhoneRule(country);
  const schema = useMemo(() => buildSchema(country), [country]);

  const {
    control,
    setValue,
    getValues,
    getFieldState,
    handleSubmit,
    formState: { errors },
  } = useForm<FormValues>({
    resolver: zodResolver(schema),
    // Seed from the persisted draft first, then fall back to the details the
    // vendor already gave at sign-up (name / phone / email captured on the user),
    // so this step arrives pre-filled instead of blank — they shouldn't have to
    // retype what they just entered. RHF captures defaultValues once at mount,
    // which is what we want here — each Edit tap mounts a fresh instance.
    defaultValues: {
      fullName:
        personalInfo.fullName || [user?.firstName, user?.lastName].filter(Boolean).join(' '),
      phone: personalInfo.phone || (user?.phone ?? ''),
      email: user?.email ?? '',
    },
  });

  // R14 — scroll the section with the first invalid field into view instead
  // of leaving the alert as the only signal. OnboardingScaffold owns the
  // ScrollView, so we forward a ref into it via its `scrollRef` prop.
  const scrollRef = useRef<React.ComponentRef<typeof ScrollView>>(null);
  const nameFieldY = useRef(0);
  const contactFieldY = useRef(0);

  useEffect(() => {
    if (!profile) return;
    const fullName = [profile.firstName, profile.lastName].filter(Boolean).join(' ');
    if (!getValues('fullName') && !getFieldState('fullName').isDirty)
      setValue('fullName', fullName);
    if (profile.phone && !getValues('phone') && !getFieldState('phone').isDirty)
      setValue('phone', nationalPhone(profile.phone, country));
    setValue('email', profile.email);
  }, [profile, country, getValues, getFieldState, setValue]);

  function onSubmit(data: FormValues): void {
    updatePersonalInfo(data);
    setStep(2);
    router.push('/(onboarding)/kitchen-details');
  }

  function onInvalid(errs: typeof errors): void {
    const firstKey = Object.keys(errs)[0];
    const y = firstKey === 'fullName' ? nameFieldY.current : contactFieldY.current;
    scrollRef.current?.scrollTo({ y: Math.max(0, y - 16), animated: true });
    const firstError = Object.values(errs)[0];
    if (firstError?.message) showAlert(t('onboarding.checkDetails'), t(firstError.message));
  }

  return (
    <OnboardingScaffold
      onCancel={cancelOnboarding}
      step={1}
      total={7}
      stepName={t('onboarding.stepPersonal')}
      title={t('onboarding.personalTitle')}
      subtitle={t('onboarding.personalSubtitle')}
      encouragement={t('onboarding.encPersonal')}
      primaryLabel={t('onboarding.continue')}
      onPrimary={handleSubmit(onSubmit, onInvalid)}
      scrollRef={scrollRef}
    >
      <SignInSummary profile={profile} />
      <AssistedSetup key={user?.id} currency={getMarket(country).currency} />
      {errors.email && (
        <Text accessibilityRole="alert" style={styles.lockedHint}>
          {t('onboarding.profileRetry')}
        </Text>
      )}
      <View style={styles.sectionLabel}>
        <Globe size={12} color={theme.colors.ink.muted} strokeWidth={2} />
        <Text style={styles.sectionLabelText}>{t('onboarding.kitchenCountry')}</Text>
      </View>
      <View style={styles.countryRow} accessibilityRole="radiogroup">
        {MARKET_CODES.map((code) => {
          const selected = code === country;
          return (
            <Pressable
              key={code}
              accessibilityRole="radio"
              accessibilityState={{ selected }}
              style={[styles.countryPill, selected && styles.countryPillSelected]}
              onPress={() => {
                countryChosen.current = true;
                if (selected) return;
                // State, city and postcode belong to the old country.
                updateKitchenDetails({
                  country: code,
                  countryChosen: true,
                  state: '',
                  city: '',
                  postalCode: '',
                });
              }}
            >
              <Text style={[styles.countryPillText, selected && styles.countryPillTextSelected]}>
                {getMarket(code).name}
              </Text>
            </Pressable>
          );
        })}
      </View>
      <Text style={styles.lockedHint}>{t('onboarding.kitchenCountryHint')}</Text>

      <View style={styles.hairline} />

      {/* ── WHO YOU ARE ─────────────────────────────────────── */}
      <View style={styles.sectionLabel}>
        <User size={12} color={theme.colors.ink.muted} strokeWidth={2} />
        <Text style={styles.sectionLabelText}>{t('onboarding.identity')}</Text>
      </View>

      <View
        style={styles.fieldCard}
        onLayout={(e) => {
          nameFieldY.current = e.nativeEvent.layout.y;
        }}
      >
        <Controller
          control={control}
          name="fullName"
          render={({ field: { onChange, onBlur, value } }) => (
            <Input
              label={t('onboarding.fullName')}
              placeholder={t('onboarding.fullNamePlaceholder')}
              onBlur={onBlur}
              onChangeText={onChange}
              value={value}
              autoCapitalize="words"
              error={errors.fullName?.message ? t(errors.fullName.message) : undefined}
            />
          )}
        />
      </View>

      {/* ── HOW WE REACH YOU ────────────────────────────────── */}
      <View style={styles.hairline} />

      <View style={styles.sectionLabel}>
        <Phone size={12} color={theme.colors.ink.muted} strokeWidth={2} />
        <Text style={styles.sectionLabelText}>{t('onboarding.contact')}</Text>
      </View>

      <View
        style={styles.fieldCard}
        onLayout={(e) => {
          contactFieldY.current = e.nativeEvent.layout.y;
        }}
      >
        <Controller
          control={control}
          name="phone"
          render={({ field: { onChange, onBlur, value } }) => (
            <Input
              label={`${t('onboarding.phoneNumber')} (${phoneRule.dialCode})`}
              placeholder={phoneRule.example}
              onBlur={onBlur}
              onChangeText={(v) => onChange(nationalPhone(v, country))}
              value={value}
              keyboardType="phone-pad"
              maxLength={20}
              helper={t('onboarding.phoneHelper')}
              error={errors.phone?.message ? t(errors.phone.message) : undefined}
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

  countryRow: {
    flexDirection: 'row',
    gap: theme.spacing[2],
    marginBottom: theme.spacing[2],
  },
  countryPill: {
    flex: 1,
    minHeight: theme.touchTarget.vendor,
    alignItems: 'center',
    justifyContent: 'center',
    borderRadius: theme.radius.DEFAULT,
    borderWidth: StyleSheet.hairlineWidth,
    borderColor: theme.colors.mist.DEFAULT,
    backgroundColor: theme.colors.paper,
  },
  countryPillSelected: {
    borderColor: theme.colors.herb.DEFAULT,
    borderWidth: 1.5,
  },
  countryPillText: {
    fontFamily: 'Inter-Medium',
    fontSize: theme.typography.size.caption.size,
    color: theme.colors.ink.soft,
  },
  countryPillTextSelected: {
    color: theme.colors.ink.DEFAULT,
    fontFamily: 'Inter-SemiBold',
  },

  // Hairline separator between sections
  hairline: {
    height: StyleSheet.hairlineWidth,
    backgroundColor: theme.colors.mist.DEFAULT,
    marginVertical: theme.spacing[4],
  },

  // Card: hairline border, no shadow, no elevation
  fieldCard: {
    borderWidth: StyleSheet.hairlineWidth,
    borderColor: theme.colors.mist.DEFAULT,
    borderRadius: theme.radius.DEFAULT,
    padding: theme.spacing[4],
    backgroundColor: theme.colors.paper,
    gap: theme.spacing[0],
  },

  lockedHint: {
    fontFamily: 'Inter',
    fontSize: theme.typography.size.caption.size,
    color: theme.colors.ink.muted,
    paddingHorizontal: theme.spacing[1],
  },

  bottomSpacer: {
    height: theme.spacing[4],
  },
});
