import { router } from 'expo-router';
import { LoginScreen } from '@homechef/mobile-shared/screens';
import { useAuth, autoLogin, signInWithCognito } from '@homechef/mobile-shared/auth';
import { authenticateWithBiometrics } from '@homechef/mobile-shared/hooks';
import { useAuthStore } from '../../store/auth-store';
import type { AuthResponse } from '@homechef/mobile-shared/types';

const BFF_URL = process.env.EXPO_PUBLIC_BFF_URL ?? '';
const AUTH_POOL = process.env.EXPO_PUBLIC_AUTH_POOL ?? 'business';
const COGNITO_CLIENT_ID = process.env.EXPO_PUBLIC_COGNITO_CLIENT_ID ?? '';

function bffToAuthResponse(body: {
  session_token: string;
  user: { id: string; email: string; role: string };
}): AuthResponse {
  return {
    user: {
      id: body.user.id,
      email: body.user.email,
      firstName: '',
      lastName: '',
      phone: '',
      role: body.user.role as AuthResponse['user']['role'],
      avatar: null,
      fcmToken: null,
      createdAt: '',
      updatedAt: '',
    },
    accessToken: body.session_token,
  };
}

export default function LoginPage() {
  const { setAuthResponse, biometricsEnabled } = useAuthStore();
  const { completeSignIn } = useAuth();

  // Hosted Cognito login: credentials + social providers live on the hosted
  // page; errors bubble to LoginScreen's inline banner.
  const handleHostedSignIn = async (provider: 'Google' | 'SignInWithApple') => {
    const { idToken } = await signInWithCognito({
      clientId: COGNITO_CLIENT_ID,
      provider,
      scheme: 'homechef-vendor',
    });
    const body = await autoLogin(BFF_URL, idToken, AUTH_POOL);
    await setAuthResponse(bffToAuthResponse(body));
    await completeSignIn();
    router.replace('/(tabs)');
  };

  const handleBiometricLogin = async () => {
    const success = await authenticateWithBiometrics();
    if (!success) throw new Error('Biometric authentication failed');
    const { accessToken } = useAuthStore.getState();
    if (!accessToken) throw new Error('No saved session found. Please sign in again.');
    router.replace('/(tabs)');
  };

  return (
    <LoginScreen
      presentation="kitchen"
      heroImage={require('../../assets/auth-food.png')}
      brand="Fe3dr · Vendor"
      title="Welcome back"
      subtitle={'Your kitchen. Your community.\nLet’s get cooking.'}
      onHostedSignIn={handleHostedSignIn}
      onNavigateToRegister={() => router.push('/(auth)/register')}
      onBiometricLogin={biometricsEnabled ? handleBiometricLogin : undefined}
    />
  );
}
