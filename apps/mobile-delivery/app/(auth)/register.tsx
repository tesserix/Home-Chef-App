import { router } from 'expo-router';
import { LoginScreen } from '@homechef/mobile-shared/screens';
import { useAuth, autoLogin, signInWithCognito } from '@homechef/mobile-shared/auth';
import { getRawFCMToken, registerDeviceToken } from '@homechef/mobile-shared/hooks';
import { useAuthStore } from '../../store/auth-store';
import { api } from '../../lib/api';

const BFF_URL = process.env.EXPO_PUBLIC_BFF_URL ?? '';
const AUTH_POOL = process.env.EXPO_PUBLIC_AUTH_POOL ?? 'business';
const COGNITO_CLIENT_ID = process.env.EXPO_PUBLIC_COGNITO_CLIENT_ID ?? '';

/** Hosted sign-up: Cognito's registration screen owns names and credentials. */
export default function RegisterPage() {
  const { setAuthResponse } = useAuthStore();
  const { completeSignIn } = useAuth();

  const handleHostedSignUp = async (provider: 'Google' | 'SignInWithApple') => {
    const { idToken } = await signInWithCognito({
      clientId: COGNITO_CLIENT_ID,
      provider,
      scheme: 'homechef-delivery',
    });
    const body = await autoLogin(BFF_URL, idToken, AUTH_POOL);
    await setAuthResponse({
      user: {
        id: body.user.id,
        email: body.user.email,
        firstName: '',
        lastName: '',
        phone: '',
        role: body.user.role as never,
        avatar: null,
        fcmToken: null,
        createdAt: '',
        updatedAt: '',
      },
      accessToken: body.session_token,
    });
    await completeSignIn();
    try {
      const fcmToken = await getRawFCMToken();
      if (fcmToken) await registerDeviceToken(api, fcmToken);
    } catch { /* non-fatal */ }
    router.replace('/(tabs)');
  };

  return (
    <LoginScreen
      brand="Fe3dr · Delivery"
      title="Start delivering"
      subtitle="A quick sign-up and you're on the road"
      onHostedSignIn={handleHostedSignUp}
      registerPrompt="Already have an account?"
      registerCta="Sign in"
      onNavigateToRegister={() => router.replace('/(auth)/login')}
    />
  );
}
