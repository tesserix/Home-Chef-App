import { SignInSummary, useSignInProfile } from '@homechef/mobile-shared/sign-in-profile';
import { deviceMarket, locateAddress, nationalPhone } from '@homechef/mobile-shared/onboarding';
import { useEffect, useMemo, useRef, useState } from 'react';
import type { MutableRefObject, RefObject } from 'react';
import {
  View,
  Text,
  TextInput,
  Pressable,
  ScrollView,
} from 'react-native';
import { KeyboardAvoidingView } from 'react-native-keyboard-controller';
import { KeyboardAwareScrollView } from '@homechef/mobile-shared/ui';
import { SafeAreaView } from 'react-native-safe-area-context';
import { useForm, Controller, type FieldErrors } from 'react-hook-form';
import { zodResolver } from '@hookform/resolvers/zod';
import { router } from 'expo-router';
import { customerColors } from '@homechef/mobile-shared/theme';

import { api } from '../../lib/api';
import { useAuthStore } from '../../store/auth-store';
import { useCustomerOnboardingStore } from '../../store/onboarding-store';
import { useCancelOnboarding } from '../../lib/use-cancel-onboarding';

import { getPhoneRule } from '@homechef/mobile-shared/validation/phone';
import { AddressCountrySelect } from '../../components/address/AddressCountrySelect';
import {
  buildUserInfoSchema,
  type PhoneCountry,
  type UserInfoForm,
} from '../../lib/user-info-schema';

// Android ripple tints — translucent tokens derived from existing colours,
// never a new literal colour (matches the ChefCard `withAlpha` convention).
const CTA_RIPPLE = `${customerColors.canvas}33`;
type UserInfoField = 'firstName' | 'lastName' | 'phone';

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

export default function UserInfoScreen() {
  const cancelOnboarding = useCancelOnboarding();
  const profile = useSignInProfile(api, '/v1');
  // Prefill from whatever the user already gave at sign-up (email signup
  // captures name + phone into the auth store; social sign-up leaves them
  // blank). Saves re-typing details we already have.
  const user = useAuthStore((s) => s.user);
  const draft = useCustomerOnboardingStore();
  const [phoneCountry, setPhoneCountry] = useState<PhoneCountry>(
    draft.phone || draft.addressLine1 ? draft.phoneCountry : deviceMarket(),
  );
  const phoneRule = getPhoneRule(phoneCountry);
  const schema = useMemo(() => buildUserInfoSchema(phoneCountry), [phoneCountry]);
  const {
    control,
    handleSubmit,
    setValue,
    getValues,
    getFieldState,
    formState: { errors },
  } = useForm<UserInfoForm>({
    resolver: zodResolver(schema),
    // Prefer the saved draft (so resuming / coming back shows what was typed),
    // then fall back to whatever sign-up captured into the auth store.
    defaultValues: {
      firstName: draft.firstName || (user?.firstName ?? ''),
      lastName: draft.lastName || (user?.lastName ?? ''),
      phone: draft.phone || (user?.phone ?? ''),
    },
  });

  const countryChosen = useRef(false);
  useEffect(() => {
    if (draft.phone || draft.addressLine1) return;
    let active = true;
    void import('expo-location')
      .then((location) => locateAddress(location))
      .then((place) => {
        if (active && place && !countryChosen.current && !getValues('phone'))
          setPhoneCountry(place.country);
      })
      .catch(() => {});
    return () => {
      active = false;
    };
  }, []);
  useEffect(() => {
    if (!profile) return;
    for (const key of ['firstName', 'lastName', 'phone'] as const) {
      const value = profile[key];
      if (value && !getValues(key) && !getFieldState(key).isDirty)
        setValue(key, key === 'phone' ? nationalPhone(value, phoneCountry) : value);
    }
  }, [profile, getValues, getFieldState, setValue, phoneCountry]);

  const [focusedField, setFocusedField] = useState<UserInfoField | null>(null);

  // R14 — scroll to + focus the first invalid field on a failed submit.
  const scrollRef = useRef<React.ComponentRef<typeof ScrollView>>(null);
  const firstNameY = useRef(0);
  const lastNameY = useRef(0);
  const phoneY = useRef(0);
  const firstNameRef = useRef<React.ComponentRef<typeof TextInput>>(null);
  const lastNameRef = useRef<React.ComponentRef<typeof TextInput>>(null);
  const phoneRef = useRef<React.ComponentRef<typeof TextInput>>(null);

  function onInvalid(errs: FieldErrors<UserInfoForm>) {
    const order: {
      key: keyof UserInfoForm;
      y: MutableRefObject<number>;
      input: RefObject<React.ComponentRef<typeof TextInput> | null>;
    }[] = [
      { key: 'firstName', y: firstNameY, input: firstNameRef },
      { key: 'lastName', y: lastNameY, input: lastNameRef },
      { key: 'phone', y: phoneY, input: phoneRef },
    ];
    const first = order.find((f) => errs[f.key]);
    if (!first) return;
    scrollRef.current?.scrollTo({ y: Math.max(0, first.y.current - 16), animated: true });
    setTimeout(() => first.input.current?.focus(), 320);
  }
  const onSubmit = (data: UserInfoForm) => {
    draft.update({
      firstName: data.firstName,
      lastName: data.lastName,
      phone: data.phone,
      phoneCountry,
      // Start the address step in the same country unless one was already entered.
      ...(draft.addressLine1 ? {} : { country: phoneCountry }),
    });
    router.push('/(onboarding)/address');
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
            <Text className="text-[13px] text-charcoal-soft">Step 1 of 3</Text>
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
            <View className="h-1 bg-coral rounded-full" style={{ width: '33%' }} />
          </View>

          {/* ── Heading ── */}
          <Text className="text-[26px] font-bold text-charcoal tracking-tight font-display mb-2">
            Your details
          </Text>
          <Text className="text-[15px] text-charcoal-soft">
            Check your name and add a number for deliveries.
          </Text>

          <SignInSummary profile={profile} />
          {/* ── First Name ── */}
          <View
            onLayout={(e) => {
              firstNameY.current = e.nativeEvent.layout.y;
            }}
          >
            <Text className="text-sm font-medium text-charcoal mb-1">First Name</Text>
            <Controller
              control={control}
              name="firstName"
              render={({ field: { onChange, onBlur, value } }) => (
                <TextInput
                  ref={firstNameRef}
                  className="h-12 bg-surface-soft rounded-lg px-4 text-base text-charcoal mb-1"
                  style={fieldBorderStyle(Boolean(errors.firstName), focusedField === 'firstName')}
                  placeholder="Enter your first name"
                  placeholderTextColor={customerColors.charcoal.soft}
                  onFocus={() => setFocusedField('firstName')}
                  onBlur={() => {
                    setFocusedField(null);
                    onBlur();
                  }}
                  onChangeText={onChange}
                  value={value}
                  autoCapitalize="words"
                  returnKeyType="next"
                  accessibilityLabel="First name"
                />
              )}
            />
            {errors.firstName ? (
              <Text className="text-xs text-destructive mb-3">{errors.firstName.message}</Text>
            ) : (
              <View className="mb-4" />
            )}
          </View>

          {/* ── Last Name ── */}
          <View
            onLayout={(e) => {
              lastNameY.current = e.nativeEvent.layout.y;
            }}
          >
            <Text className="text-sm font-medium text-charcoal mb-1">Last Name</Text>
            <Controller
              control={control}
              name="lastName"
              render={({ field: { onChange, onBlur, value } }) => (
                <TextInput
                  ref={lastNameRef}
                  className="h-12 bg-surface-soft rounded-lg px-4 text-base text-charcoal mb-1"
                  style={fieldBorderStyle(Boolean(errors.lastName), focusedField === 'lastName')}
                  placeholder="Enter your last name"
                  placeholderTextColor={customerColors.charcoal.soft}
                  onFocus={() => setFocusedField('lastName')}
                  onBlur={() => {
                    setFocusedField(null);
                    onBlur();
                  }}
                  onChangeText={onChange}
                  value={value}
                  autoCapitalize="words"
                  returnKeyType="next"
                  accessibilityLabel="Last name"
                />
              )}
            />
            {errors.lastName ? (
              <Text className="text-xs text-destructive mb-3">{errors.lastName.message}</Text>
            ) : (
              <View className="mb-4" />
            )}
          </View>

          {/* ── Phone ── */}
          <View
            onLayout={(e) => {
              phoneY.current = e.nativeEvent.layout.y;
            }}
          >
            <AddressCountrySelect
              value={phoneCountry}
              onChange={(code) => {
                countryChosen.current = true;
                if (code === phoneCountry) return;
                setPhoneCountry(code);
                setValue('phone', '');
              }}
            />
            <Text className="text-sm font-medium text-charcoal mb-1">
              Phone Number ({phoneRule.dialCode})
            </Text>
            <Controller
              control={control}
              name="phone"
              render={({ field: { onChange, onBlur, value } }) => (
                <TextInput
                  ref={phoneRef}
                  className="h-12 bg-surface-soft rounded-lg px-4 text-base text-charcoal mb-1"
                  style={fieldBorderStyle(Boolean(errors.phone), focusedField === 'phone')}
                  placeholder={phoneRule.example}
                  placeholderTextColor={customerColors.charcoal.soft}
                  onFocus={() => setFocusedField('phone')}
                  onBlur={() => {
                    setFocusedField(null);
                    onBlur();
                  }}
                  onChangeText={(v) => onChange(nationalPhone(v, phoneCountry))}
                  value={value}
                  keyboardType="phone-pad"
                  maxLength={20}
                  autoComplete="tel-national"
                  returnKeyType="done"
                  accessibilityLabel="Phone number"
                />
              )}
            />
            {errors.phone ? (
              <Text className="text-xs text-destructive mb-3">{errors.phone.message}</Text>
            ) : (
              <View className="mb-4" />
            )}
          </View>

          {/* ── Primary CTA ── */}
          {/* iOS Pressable pattern: visual styles on inner View */}
          <Pressable
            onPress={() => void handleSubmit(onSubmit, onInvalid)()}
            accessibilityRole="button"
            accessibilityLabel="Continue to address"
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
