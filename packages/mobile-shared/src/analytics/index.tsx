import React, { useEffect, useState } from 'react';
import { StyleSheet, Switch, Text, View } from 'react-native';
import { colors, spacing } from '../theme/tokens';
import type { Analytics } from './client';

export { createAnalytics, type Analytics } from './client';

/** Identifies the signed-in account and records route patterns, never ids in paths. */
export function useAnalytics(analytics: Analytics, userId: string | null | undefined, segments: readonly string[]) {
  const screen = segments.join('/') || 'index';
  const privateFlow = /(onboarding|staff|\(auth\))/.test(screen);
  useEffect(() => void analytics.identify(privateFlow ? null : userId), [analytics, userId, privateFlow]);
  useEffect(() => void analytics.screen(screen), [analytics, screen]);
}

export function AnalyticsSetting({ analytics }: { analytics: Analytics }) {
  const [enabled, setEnabled] = useState(true);
  useEffect(() => void analytics.isEnabled().then(setEnabled), [analytics]);
  return (
    <View style={styles.row}>
      <View style={styles.text}>
        <Text style={styles.title}>Share usage analytics</Text>
        <Text style={styles.detail}>Screens you visit and app errors, linked to your account ID.</Text>
      </View>
      <Switch
        accessibilityLabel="Share usage analytics"
        value={enabled}
        onValueChange={(next) => {
          setEnabled(next);
          void analytics.setEnabled(next);
        }}
      />
    </View>
  );
}

const styles = StyleSheet.create({
  row: { flexDirection: 'row', alignItems: 'center', gap: spacing[3], paddingVertical: spacing[3] },
  text: { flex: 1 },
  title: { color: colors.ink.DEFAULT, fontSize: 16, fontWeight: '500' },
  detail: { color: colors.ink.soft, fontSize: 13 },
});
