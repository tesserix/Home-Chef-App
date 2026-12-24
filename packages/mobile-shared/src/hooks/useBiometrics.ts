// Biometric authentication hook (D-08)
// Behavior: optional setting, unlock cached JWT on app resume from background
// Does NOT re-authenticate with the server — only unlocks the secure store token
// Source: expo-local-authentication v55 docs

import { useCallback, useEffect, useRef, useState } from 'react';
import { AppState, AppStateStatus } from 'react-native';
import * as LocalAuthentication from 'expo-local-authentication';
import { useAuthStore } from './useAuth';

export async function checkBiometricCapability(): Promise<{
  hasHardware: boolean;
  isEnrolled: boolean;
}> {
  const [hasHardware, isEnrolled] = await Promise.all([
    LocalAuthentication.hasHardwareAsync(),
    LocalAuthentication.isEnrolledAsync(),
  ]);
  return { hasHardware, isEnrolled };
}

export async function authenticateWithBiometrics(): Promise<boolean> {
  const { hasHardware, isEnrolled } = await checkBiometricCapability();
  if (!hasHardware || !isEnrolled) return false;

  const result = await LocalAuthentication.authenticateAsync({
    promptMessage: 'Authenticate to continue',
    fallbackLabel: 'Use password',
    cancelLabel: 'Cancel',
  });
  return result.success;
}

/**
 * Hook that prompts for biometrics when the app returns from background.
 * Only active when ALL three conditions are true:
 *   1. isLoading === false  (hydrateFromStorage has completed — store values are real)
 *   2. isAuthenticated === true
 *   3. biometricsEnabled === true
 *
 * If any condition is false the AppState listener is not registered, preventing
 * the race condition where the prompt fires before hydrateFromStorage resolves.
 *
 * If biometric auth fails or is cancelled, onLockout is called — caller should
 * navigate to /(auth)/login.
 */
export function useBiometricLock(options: { onLockout: () => void }) {
  const { isAuthenticated, isLoading, biometricsEnabled } = useAuthStore();
  const [isLocked, setIsLocked] = useState(false);
  const onLockout = useRef(options.onLockout);
  onLockout.current = options.onLockout;
  const unlock = useRef<() => Promise<void>>(async () => {});
  const retryUnlock = useCallback(() => unlock.current(), []);

  useEffect(() => {
    if (isLoading || !isAuthenticated || !biometricsEnabled) {
      setIsLocked(false);
      return;
    }
    let disposed = false;
    let pending = false;
    let backgrounded = AppState.currentState === 'background';
    let generation = 0;
    setIsLocked(backgrounded);
    const prompt = async () => {
      if (disposed || pending || backgrounded) return;
      pending = true;
      const started = generation;
      const success = await authenticateWithBiometrics().catch(() => false);
      pending = false;
      if (disposed || backgrounded) return;
      if (generation !== started) {
        // A second real background transition invalidated the old prompt.
        void prompt();
        return;
      }
      if (success) setIsLocked(false);
      else onLockout.current();
    };
    unlock.current = prompt;
    const subscription = AppState.addEventListener('change', (next: AppStateStatus) => {
      // iOS permission sheets and Face ID itself cause inactive → active.
      // Only a real trip into the background needs another unlock.
      if (next === 'background' && !backgrounded) {
        generation++;
        backgrounded = true;
        setIsLocked(true);
      } else if (next === 'active' && backgrounded) {
        backgrounded = false;
        return prompt();
      }
    });
    return () => {
      disposed = true;
      subscription.remove();
    };
  }, [isLoading, isAuthenticated, biometricsEnabled]);

  return { isLocked, retryUnlock };
}
