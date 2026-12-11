import { useEffect, useMemo, useRef, useState } from 'react';
import type { MutableRefObject, RefObject } from 'react';
import {
  View,
  Text,
  TextInput,
  Pressable,
  KeyboardAvoidingView,
  Platform,
  ScrollView,
} from 'react-native';
import { SafeAreaView } from 'react-native-safe-area-context';
import { useForm, Controller, type FieldErrors } from 'react-hook-form';
import { zodResolver } from '@hookform/resolvers/zod';
import { router } from 'expo-router';
import { customerColors } from '@homechef/mobile-shared/theme';
import { useAuth } from '@homechef/mobile-shared/auth';
import { api } from '../../lib/api';
import { useAuthStore } from '../../store/auth-store';
import { useCustomerOnboardingStore } from '../../store/onboarding-store';
import { useCancelOnboarding } from '../../lib/use-cancel-onboarding';
import { useAlert } from '@homechef/mobile-shared/ui';
import { getPhoneRule, sanitizePhoneInput } from '@homechef/mobile-shared/validation/phone';
import { AddressCountrySelect } from '../../components/address/AddressCountrySelect';
import { buildUserInfoSchema, type PhoneCountry, type UserInfoForm } from '../../lib/user-info-schema';

// Android ripple tints — translucent tokens derived from existing colours,
// never a new literal colour (matches the ChefCard `withAlpha` convention).
const CTA_RIPPLE = `${customerColors.canvas}33`;
const GHOST_RIPPLE = `${customerColors.coral.DEFAULT}22`;

type UserInfoField = 'firstName' | 'lastName' | 'phone';

// Minimal shape check to gate the OTP request when the user types their own
// email (the identity-provided email is already valid). The server is the real
// validator; this only stops obviously-broken addresses from firing a request.
const isValidEmail = (v: string): boolean => /^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(v);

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
  const { showAlert } = useAlert();
  // Prefill from whatever the user already gave at sign-up (email signup
  // captures name + phone into the auth store; social sign-up leaves them
  // blank). Saves re-typing details we already have.
  const user = useAuthStore((s) => s.user);
  const draft = useCustomerOnboardingStore();
  const [phoneCountry, setPhoneCountry] = useState<PhoneCountry>(draft.phoneCountry ?? 'IN');
  const phoneRule = getPhoneRule(phoneCountry);
  const schema = useMemo(() => buildUserInfoSchema(phoneCountry), [phoneCountry]);
  const {
    control,
    handleSubmit,
    setValue,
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

  // The verified identity from the BFF session (populated by auto-login /
  // social / silent-refresh). The Zustand store's `user` is only set on the
  // email-login path, so on a silent or social sign-in `user?.email` is empty —
  // which used to leave this field blank AND disable "Send verification code",
  // dead-ending the wizard. Prefer the session identity, fall back to the store.
  const { user: identity } = useAuth();
  const identityEmail = (identity?.email ?? user?.email ?? '').trim();
  // When the identity carries an email we lock the field to it; otherwise the
  // user must be able to TYPE one so the email-OTP flow can run at all.
  const emailLocked = identityEmail.length > 0;
  const [emailInput, setEmailInput] = useState(identityEmail);
  const [emailFieldFocused, setEmailFieldFocused] = useState(false);
  // The session identity resolves after first paint; backfill the input once it
  // arrives, without clobbering anything the user already typed.
  useEffect(() => {
    if (identityEmail && !emailInput) setEmailInput(identityEmail);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [identityEmail]);
  const email = (emailLocked ? identityEmail : emailInput).trim();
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
    const order: { key: keyof UserInfoForm; y: MutableRefObject<number>; input: RefObject<React.ComponentRef<typeof TextInput> | null> }[] = [
      { key: 'firstName', y: firstNameY, input: firstNameRef },
      { key: 'lastName', y: lastNameY, input: lastNameRef },
      { key: 'phone', y: phoneY, input: phoneRef },
    ];
    const first = order.find((f) => errs[f.key]);
    if (!first) return;
    scrollRef.current?.scrollTo({ y: Math.max(0, first.y.current - 16), animated: true });
    setTimeout(() => first.input.current?.focus(), 320);
  }
  const [emailVerified, setEmailVerified] = useState(draft.emailVerified);
  const [otpSent, setOtpSent] = useState(false);
  const [code, setCode] = useState('');
  const [codeFocused, setCodeFocused] = useState(false);
  const [sending, setSending] = useState(false);
  const [verifying, setVerifying] = useState(false);
  const [cooldown, setCooldown] = useState(0);

  useEffect(() => {
    if (cooldown <= 0) return;
    const id = setInterval(() => setCooldown((s) => (s > 0 ? s - 1 : 0)), 1000);
    return () => clearInterval(id);
  }, [cooldown]);

  const apiError = (err: unknown, fallback: string): string => {
    const e = err as { response?: { data?: { error?: string } } };
    return e?.response?.data?.error || fallback;
  };

  const sendCode = async (): Promise<void> => {
    if (sending || cooldown > 0 || !isValidEmail(email)) return;
    setSending(true);
    try {
      await api.post('/v1/account/email/otp/request', { email });
      setOtpSent(true);
      setCooldown(60);
    } catch (err) {
      showAlert('Verify email', apiError(err, "Couldn't send the code. Please try again."));
    } finally {
      setSending(false);
    }
  };

  const confirmCode = async (): Promise<void> => {
    if (verifying || code.length !== 6) return;
    setVerifying(true);
    try {
      await api.post('/v1/account/email/otp/verify', { email, code });
      setEmailVerified(true);
      draft.update({ emailVerified: true });
    } catch (err) {
      showAlert('Verify email', apiError(err, 'That code is incorrect or expired.'));
    } finally {
      setVerifying(false);
    }
  };

  const onSubmit = (data: UserInfoForm) => {
    if (!emailVerified) {
      showAlert('Verify email', 'Please verify your email before continuing.');
      return;
    }
    draft.update({
      firstName: data.firstName,
      lastName: data.lastName,
      phone: data.phone,
      phoneCountry,
      // Start the address step in the same country unless one was already entered.
      ...(draft.addressLine1 ? {} : { country: phoneCountry }),
      emailVerified: true,
    });
    router.push('/(onboarding)/address');
  };

  return (
    <SafeAreaView className="flex-1 bg-canvas" edges={['top', 'left', 'right']}>
      <KeyboardAvoidingView
        className="flex-1"
        behavior={Platform.OS === 'ios' ? 'padding' : 'height'}
      >
        <ScrollView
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
            Tell us about yourself
          </Text>
          <Text className="text-[15px] text-charcoal-soft mb-8">
            We need a few details to set up your account.
          </Text>

          {/* ── First Name ── */}
          <View onLayout={(e) => { firstNameY.current = e.nativeEvent.layout.y; }}>
            <Text className="text-sm font-medium text-charcoal mb-1">
              First Name
            </Text>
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
              <Text className="text-xs text-destructive mb-3">
                {errors.firstName.message}
              </Text>
            ) : (
              <View className="mb-4" />
            )}
          </View>

          {/* ── Last Name ── */}
          <View onLayout={(e) => { lastNameY.current = e.nativeEvent.layout.y; }}>
            <Text className="text-sm font-medium text-charcoal mb-1">
              Last Name
            </Text>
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
              <Text className="text-xs text-destructive mb-3">
                {errors.lastName.message}
              </Text>
            ) : (
              <View className="mb-4" />
            )}
          </View>

          {/* ── Phone ── */}
          <View onLayout={(e) => { phoneY.current = e.nativeEvent.layout.y; }}>
            <AddressCountrySelect
              value={phoneCountry}
              onChange={(code) => {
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
                  onChangeText={(v) => onChange(sanitizePhoneInput(v, phoneCountry))}
                  value={value}
                  keyboardType="phone-pad"
                  maxLength={phoneRule.length}
                  returnKeyType="done"
                  accessibilityLabel="Phone number"
                />
              )}
            />
            {errors.phone ? (
              <Text className="text-xs text-destructive mb-3">
                {errors.phone.message}
              </Text>
            ) : (
              <View className="mb-4" />
            )}
          </View>

          {/* ── Email verification ── */}
          <Text className="text-sm font-medium text-charcoal mb-1">Email</Text>
          {emailLocked ? (
            <View className="h-12 bg-surface-soft rounded-lg px-4 flex-row items-center justify-between mb-1">
              <Text className="text-base text-charcoal-soft flex-1" numberOfLines={1}>
                {email}
              </Text>
              {emailVerified && (
                <Text className="text-xs font-semibold text-coral ml-2">Verified ✓</Text>
              )}
            </View>
          ) : (
            <View className="mb-1">
              <TextInput
                className="h-12 bg-surface-soft rounded-lg px-4 text-base text-charcoal"
                style={fieldBorderStyle(false, emailFieldFocused)}
                placeholder="you@example.com"
                placeholderTextColor={customerColors.charcoal.soft}
                value={emailInput}
                onChangeText={(v) => {
                  setEmailInput(v);
                  // Editing the address invalidates any code already sent or
                  // verified for the previous one.
                  if (emailVerified) setEmailVerified(false);
                  if (otpSent) setOtpSent(false);
                }}
                onFocus={() => setEmailFieldFocused(true)}
                onBlur={() => setEmailFieldFocused(false)}
                keyboardType="email-address"
                autoCapitalize="none"
                autoCorrect={false}
                autoComplete="email"
                returnKeyType="done"
                accessibilityLabel="Email address"
              />
              {emailVerified && (
                <Text className="text-xs font-semibold text-coral mt-1">Verified ✓</Text>
              )}
            </View>
          )}

          {!emailVerified &&
            (!otpSent ? (
              <Pressable
                onPress={() => void sendCode()}
                disabled={sending || !isValidEmail(email)}
                accessibilityRole="button"
                accessibilityLabel="Send verification code"
                android_ripple={{ color: GHOST_RIPPLE, borderless: false }}
              >
                {({ pressed }) => (
                  <View
                    className={`rounded-lg min-h-[44px] items-center justify-center mt-2 mb-4 border border-coral ${
                      pressed ? 'opacity-90' : ''
                    }`}
                  >
                    <Text className="text-coral font-semibold text-sm">
                      {sending ? 'Sending…' : 'Send verification code'}
                    </Text>
                  </View>
                )}
              </Pressable>
            ) : (
              <View className="mt-2 mb-4">
                <Text className="text-[13px] text-charcoal-soft mb-2">
                  Enter the 6-digit code we emailed you.
                </Text>
                <TextInput
                  className="h-12 bg-surface-soft rounded-lg px-4 text-base text-charcoal tracking-[8px] mb-2"
                  style={fieldBorderStyle(false, codeFocused)}
                  placeholder="000000"
                  placeholderTextColor={customerColors.charcoal.soft}
                  value={code}
                  onChangeText={(v) => setCode(v.replace(/\D/g, '').slice(0, 6))}
                  onFocus={() => setCodeFocused(true)}
                  onBlur={() => setCodeFocused(false)}
                  keyboardType="number-pad"
                  maxLength={6}
                  accessibilityLabel="Verification code"
                />
                <Pressable
                  onPress={() => void confirmCode()}
                  disabled={verifying || code.length !== 6}
                  accessibilityRole="button"
                  accessibilityLabel="Verify code"
                  android_ripple={{ color: CTA_RIPPLE, borderless: false }}
                >
                  {({ pressed }) => (
                    <View
                      className={`rounded-lg min-h-[44px] items-center justify-center bg-coral ${
                        pressed || verifying || code.length !== 6 ? 'opacity-90' : ''
                      }`}
                    >
                      <Text className="text-canvas font-semibold text-sm">
                        {verifying ? 'Verifying…' : 'Verify code'}
                      </Text>
                    </View>
                  )}
                </Pressable>
                <Pressable
                  onPress={() => void sendCode()}
                  disabled={cooldown > 0 || sending}
                  accessibilityRole="button"
                  accessibilityLabel={cooldown > 0 ? `Resend code in ${cooldown} seconds` : 'Resend code'}
                  hitSlop={8}
                  className="mt-2 items-center min-h-[44px] justify-center"
                  android_ripple={{ color: GHOST_RIPPLE, borderless: false }}
                >
                  {({ pressed }) => (
                    <Text
                      className={`text-[13px] text-charcoal-soft ${
                        pressed && Platform.OS === 'ios' ? 'opacity-70' : ''
                      }`}
                    >
                      {cooldown > 0 ? `Resend in ${cooldown}s` : 'Resend code'}
                    </Text>
                  )}
                </Pressable>
              </View>
            ))}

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
                <Text className="text-canvas font-semibold text-base">
                  Continue
                </Text>
              </View>
            )}
          </Pressable>
        </ScrollView>
      </KeyboardAvoidingView>
    </SafeAreaView>
  );
}
