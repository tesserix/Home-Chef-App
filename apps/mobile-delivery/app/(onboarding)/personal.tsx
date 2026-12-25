import { deviceMarket, locateAddress, nationalPhone } from '@homechef/mobile-shared/onboarding';
import { useState, useEffect, useRef } from 'react';
import {
  View,
  Text,
  TextInput,
  TouchableOpacity,
  ActivityIndicator,
} from 'react-native';
import { KeyboardAwareScrollView } from '@homechef/mobile-shared/ui';
import { useForm, Controller } from 'react-hook-form';
import { zodResolver } from '@hookform/resolvers/zod';
import { z } from 'zod';
import { router } from 'expo-router';
import { SafeAreaView } from 'react-native-safe-area-context';
import { api } from '../../lib/api';
import { useDriverOnboardingStore } from '../../store/onboarding-store';
import { getPhoneRule, isValidPhone } from '@homechef/mobile-shared/utils';
import { useAlert } from '@homechef/mobile-shared/ui';

const VEHICLE_TYPES = [
  { label: 'Bike', value: 'bike' },
  { label: 'Scooter', value: 'scooter' },
  { label: 'Car', value: 'car' },
  { label: 'Van', value: 'van' },
] as const;

const personalSchema = z
  .object({
    country: z.enum(['IN', 'AU', 'NZ']),
    state: z.string(),
    city: z.string().min(2, 'City must be at least 2 characters'),
    vehicleType: z.enum(['bike', 'scooter', 'car', 'van']),
    emergencyContact: z.string().min(2, 'Emergency contact name is required'),
    emergencyPhone: z.string(),
    dateOfBirth: z.string().optional(),
  })
  .superRefine((data, ctx) => {
    if (!isValidPhone(data.emergencyPhone, data.country))
      ctx.addIssue({
        code: 'custom',
        path: ['emergencyPhone'],
        message: `Enter a valid ${data.country} mobile number without the leading 0`,
      });
    if (data.country !== 'IN' && !data.state)
      ctx.addIssue({ code: 'custom', path: ['state'], message: 'Select your state or region' });
  });

type PersonalFormData = z.infer<typeof personalSchema>;

export default function PersonalScreen() {
  const { showAlert } = useAlert();
  const [isSubmitting, setIsSubmitting] = useState(false);
  const { personalInfo, updatePersonalInfo, setStep } = useDriverOnboardingStore();

  const {
    control,
    getValues,
    watch,
    setValue,
    handleSubmit,
    formState: { errors },
  } = useForm<PersonalFormData>({
    resolver: zodResolver(personalSchema),
    defaultValues: {
      country:
        personalInfo.countryChosen || personalInfo.city || personalInfo.state || personalInfo.emergencyPhone
          ? personalInfo.country
          : deviceMarket(),
      state: personalInfo.state ?? '',
      city: personalInfo.city,
      vehicleType: personalInfo.vehicleType,
      emergencyContact: personalInfo.emergencyContact,
      emergencyPhone: personalInfo.emergencyPhone,
      dateOfBirth: personalInfo.dateOfBirth,
    },
  });

  const manualCountry = useRef(false);
  useEffect(() => {
    if (personalInfo.countryChosen || personalInfo.city || personalInfo.state || personalInfo.emergencyPhone) return;
    let active = true;
    void import('expo-location')
      .then((location) => locateAddress(location))
      .then((place) => {
        if (
          !active ||
          !place ||
          manualCountry.current ||
          getValues('city') ||
          getValues('state') ||
          getValues('emergencyPhone')
        )
          return;
        setValue('country', place.country);
        setValue('city', place.city);
      })
      .catch(() => {});
    return () => {
      active = false;
    };
  }, []);
  const country = watch('country');
  const phoneRule = getPhoneRule(country);
  const [regions, setRegions] = useState<Array<{ code: string; name: string }>>([]);
  const [regionError, setRegionError] = useState(false);
  const [regionAttempt, setRegionAttempt] = useState(0);
  useEffect(() => {
    let active = true;
    setRegions([]);
    setRegionError(false);
    api
      .get(`/locations/countries/${country}/states`)
      .then(({ data }) => {
        if (active) setRegions(data.data ?? data);
      })
      .catch(() => {
        if (active) setRegionError(true);
      });
    return () => {
      active = false;
    };
  }, [country, regionAttempt]);
  const onSubmit = async (data: PersonalFormData) => {
    setIsSubmitting(true);
    try {
      await api.post('/driver/onboarding/personal', {
        country: data.country,
        state: data.state,
        city: data.city,
        emergencyContact: data.emergencyContact,
        emergencyPhone: data.emergencyPhone,
        vehicleType: data.vehicleType,
        dateOfBirth: data.dateOfBirth || undefined,
      });
      updatePersonalInfo(data);
      setStep(2);
      router.push('/(onboarding)/vehicle');
    } catch (err: unknown) {
      const message =
        err instanceof Error ? err.message : 'Failed to save personal info. Please try again.';
      showAlert('Error', message);
    } finally {
      setIsSubmitting(false);
    }
  };

  return (
    <SafeAreaView className="flex-1 bg-bone" edges={['bottom']}>
      <KeyboardAwareScrollView className="flex-1 px-6" keyboardShouldPersistTaps="handled">
        {/* Progress bar */}
        <View className="mt-4 mb-6 h-1 bg-mist rounded-full">
          <View className="h-1 bg-herb rounded-full" style={{ width: '16.67%' }} />
        </View>

        <Text className="font-display text-2xl font-semibold text-ink mb-2">
          Personal Information
        </Text>
        <Text className="text-ink-muted mb-6">Tell us about yourself to get started</Text>

        <Text className="text-sm font-medium text-ink-soft mb-2">Country</Text>
        <View className="flex-row gap-2 mb-4">
          {(['IN', 'AU', 'NZ'] as const).map((code) => (
            <TouchableOpacity
              key={code}
              accessibilityRole="radio"
              accessibilityState={{ selected: country === code }}
              accessibilityLabel={{ IN: 'India', AU: 'Australia', NZ: 'New Zealand' }[code]}
              onPress={() => {
                manualCountry.current = true;
                setValue('country', code);
                setValue('state', '');
              }}
              className="border border-mist rounded-lg px-3 py-3"
            >
              <Text>
                {code === country ? '✓ ' : ''}
                {{ IN: 'India', AU: 'Australia', NZ: 'New Zealand' }[code]}
              </Text>
            </TouchableOpacity>
          ))}
        </View>
        <Text className="text-sm font-medium text-ink-soft mb-2">State or region</Text>
        {regionError ? (
          <TouchableOpacity
            accessibilityRole="button"
            onPress={() => setRegionAttempt((v) => v + 1)}
          >
            <Text>Could not load regions. Tap to retry.</Text>
          </TouchableOpacity>
        ) : (
          <Controller
            control={control}
            name="state"
            render={({ field: { value, onChange } }) => (
              <View className="flex-row flex-wrap gap-2 mb-4">
                {regions.map((region) => (
                  <TouchableOpacity
                    key={region.code}
                    accessibilityRole="radio"
                    accessibilityState={{ selected: value === region.code }}
                    onPress={() => onChange(region.code)}
                    className="border border-mist rounded-lg px-3 py-3"
                  >
                    <Text>
                      {value === region.code ? '✓ ' : ''}
                      {region.name}
                    </Text>
                  </TouchableOpacity>
                ))}
              </View>
            )}
          />
        )}
        {errors.state && <Text className="text-paprika">{errors.state.message}</Text>}
        {/* City */}
        <View className="mb-4">
          <Text className="text-sm font-medium text-ink-soft mb-1">
            City <Text className="text-paprika">*</Text>
          </Text>
          <Controller
            control={control}
            name="city"
            render={({ field: { onChange, onBlur, value } }) => (
              <TextInput
                className={`border rounded-lg px-4 py-3 text-ink ${errors.city ? 'border-paprika' : 'border-mist-strong'}`}
                placeholder="Enter your city"
                onBlur={onBlur}
                onChangeText={onChange}
                value={value}
              />
            )}
          />
          {errors.city && <Text className="text-paprika text-sm mt-1">{errors.city.message}</Text>}
        </View>

        {/* Vehicle Type */}
        <View className="mb-4">
          <Text className="text-sm font-medium text-ink-soft mb-2">
            Vehicle Type <Text className="text-paprika">*</Text>
          </Text>
          <Controller
            control={control}
            name="vehicleType"
            render={({ field: { onChange, value } }) => (
              <View className="flex-row gap-2 flex-wrap">
                {VEHICLE_TYPES.map((type) => (
                  <TouchableOpacity
                    key={type.value}
                    onPress={() => onChange(type.value)}
                    className={`px-4 py-2 rounded-full border ${
                      value === type.value ? 'bg-herb border-herb' : 'bg-bone border-mist-strong'
                    }`}
                  >
                    <Text
                      className={`font-medium ${
                        value === type.value ? 'text-paper' : 'text-ink-soft'
                      }`}
                    >
                      {type.label}
                    </Text>
                  </TouchableOpacity>
                ))}
              </View>
            )}
          />
          {errors.vehicleType && (
            <Text className="text-paprika text-sm mt-1">{errors.vehicleType.message}</Text>
          )}
        </View>

        {/* Emergency Contact Name */}
        <View className="mb-4">
          <Text className="text-sm font-medium text-ink-soft mb-1">
            Emergency Contact Name <Text className="text-paprika">*</Text>
          </Text>
          <Controller
            control={control}
            name="emergencyContact"
            render={({ field: { onChange, onBlur, value } }) => (
              <TextInput
                className={`border rounded-lg px-4 py-3 text-ink ${errors.emergencyContact ? 'border-paprika' : 'border-mist-strong'}`}
                placeholder="Full name of emergency contact"
                onBlur={onBlur}
                onChangeText={onChange}
                value={value}
              />
            )}
          />
          {errors.emergencyContact && (
            <Text className="text-paprika text-sm mt-1">{errors.emergencyContact.message}</Text>
          )}
        </View>

        {/* Emergency Phone */}
        <View className="mb-4">
          <Text className="text-sm font-medium text-ink-soft mb-1">
            Emergency Contact Phone <Text className="text-paprika">*</Text>
          </Text>
          <Controller
            control={control}
            name="emergencyPhone"
            render={({ field: { onChange, onBlur, value } }) => (
              <TextInput
                className={`border rounded-lg px-4 py-3 text-ink ${errors.emergencyPhone ? 'border-paprika' : 'border-mist-strong'}`}
                placeholder={`${phoneRule.dialCode} · ${phoneRule.example}`}
                keyboardType="phone-pad"
                maxLength={20}
                onBlur={onBlur}
                onChangeText={(v) => onChange(nationalPhone(v, country))}
                value={value}
              />
            )}
          />
          {errors.emergencyPhone && (
            <Text className="text-paprika text-sm mt-1">{errors.emergencyPhone.message}</Text>
          )}
        </View>

        {/* Date of Birth (optional) */}
        <View className="mb-8">
          <Text className="text-sm font-medium text-ink-soft mb-1">
            Date of Birth <Text className="text-ink-muted">(optional)</Text>
          </Text>
          <Controller
            control={control}
            name="dateOfBirth"
            render={({ field: { onChange, onBlur, value } }) => (
              <TextInput
                className="border border-mist-strong rounded-lg px-4 py-3 text-ink"
                placeholder="YYYY-MM-DD"
                onBlur={onBlur}
                onChangeText={onChange}
                value={value}
              />
            )}
          />
        </View>
      </KeyboardAwareScrollView>

      {/* Next Button */}
      <View className="px-6 py-4 border-t border-mist">
        <TouchableOpacity
          onPress={() => handleSubmit(onSubmit)()}
          disabled={isSubmitting}
          className={`w-full py-4 rounded-xl items-center ${isSubmitting ? 'bg-herb-soft' : 'bg-herb'}`}
        >
          {isSubmitting ? (
            <ActivityIndicator color="white" />
          ) : (
            <Text className="text-paper font-semibold text-base">Next</Text>
          )}
        </TouchableOpacity>
      </View>
    </SafeAreaView>
  );
}
