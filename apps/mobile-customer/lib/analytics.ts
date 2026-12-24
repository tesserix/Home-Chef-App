import AsyncStorage from '@react-native-async-storage/async-storage';
import { createAnalytics } from '@homechef/mobile-shared/analytics';
import Constants from 'expo-constants';
import PostHog from 'posthog-react-native';
import { Platform } from 'react-native';

export const analytics = createAnalytics({
  PostHog,
  storage: AsyncStorage,
  key: process.env.EXPO_PUBLIC_POSTHOG_KEY,
  environment: process.env.EXPO_PUBLIC_POSTHOG_ENVIRONMENT,
  app: 'customer',
  platform: Platform.OS,
  version: Constants.expoConfig?.version ?? 'unknown',
});
