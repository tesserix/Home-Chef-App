import { useState } from 'react';
import { useMutation, useQuery } from '@tanstack/react-query';
import { api } from '../../lib/api';
import { useKitchen } from '../../store/kitchen';
import { useAuthStore } from '../../store/auth-store';
import { ActivityIndicator, Pressable, StyleSheet, Text, View } from 'react-native';
import * as WebBrowser from 'expo-web-browser';
import { CheckCircle2, ChevronDown, ChevronUp, Globe, TriangleAlert } from 'lucide-react-native';
import { getServerErrorMessage } from '@homechef/mobile-shared/api';
import { theme } from '@homechef/mobile-shared/theme';
import { useAlert } from '@homechef/mobile-shared/ui';
import {
  useCreateStripeAccount,
  useRefreshStripeOnboardingLink,
  useStripeConnectStatus,
} from '../../hooks/useStripeConnect';

// Stripe Connect payouts for AU/NZ kitchens. Stripe must hold an account in the
// kitchen's registered country, so there is no country picker and no switch back
// to Cashfree (which only pays Indian bank accounts).
//
// KYC happens on Stripe's hosted pages. We open them in the system browser
// (not a WebView) because Stripe blocks embedded webviews for identity
// verification, and poll the status afterwards since the redirect lands on the
// web portal, never back in the app.

interface PracticeStatus {
  directCharges?: boolean;
  configured: boolean;
  liveConfigured: boolean;
  connected?: boolean;
  ready?: boolean;
  paid?: boolean;
  onboardingUrl?: string;
}

export function StripeConnectCard({ country, currency }: { country: string; currency: string }) {
  const { showAlert } = useAlert();
  const [open, setOpen] = useState(true);
  const kitchen = useKitchen(state => state.selected?.id);
  const owner = useAuthStore(state => state.user?.id);
  const practice = useQuery({
    queryKey: ['chef', 'stripe-sandbox', country, owner, kitchen ?? 'own'],
    queryFn: () => api.get<PracticeStatus>('/chef/stripe/sandbox').then(r => r.data),
    refetchOnMount: 'always',
    retry: false,
  });
  const runPractice = useMutation({
    mutationFn: (action: 'connect' | 'checkout') =>
      api.post<PracticeStatus>('/chef/stripe/sandbox/' + action, {}).then(r => r.data),
    onSuccess: async result => {
      if (result.onboardingUrl?.startsWith('https://connect.stripe.com/')) {
        await WebBrowser.openBrowserAsync(result.onboardingUrl);
      }
      await practice.refetch();
    },
    onError: e => showAlert('Practice checkout', getServerErrorMessage(e, 'Please try again later.')),
  });
  const test = practice.data;

  const { data, isLoading, isError, refetch } = useStripeConnectStatus(open);
  const enable = useMutation({
    mutationFn: () => api.put('/chef/payment-provider?environment=live', { provider: 'stripe', standalone: true }),
    onSuccess: async () => { await refetch(); },
    onError: e => showAlert('Stripe activation', getServerErrorMessage(e, 'Refresh your account before trying again.')),
  });
  const createAccount = useCreateStripeAccount();
  const refreshLink = useRefreshStripeOnboardingLink();

  const connected = data?.connected ?? false;
  const ready = Boolean(data?.connected && data.chargesEnabled && data.payoutsEnabled && (!data.directCharges || data.directReady));
  const busy = createAccount.isPending || refreshLink.isPending;

  async function openOnboarding(url: string): Promise<void> {
    await WebBrowser.openBrowserAsync(url);
    // The chef is back from Stripe — re-read capabilities rather than waiting
    // for the poll interval, so a completed KYC reflects immediately.
    void refetch();
  }

  function onStart(): void {
    createAccount.mutate(country, {
      onSuccess: (link) => void openOnboarding(link.onboardingUrl),
      onError: (err) =>
        showAlert(
          'Could not start Stripe onboarding',
          getServerErrorMessage(err, 'Please try again in a moment.'),
        ),
    });
  }

  function onResume(): void {
    refreshLink.mutate(undefined, {
      onSuccess: (link) => void openOnboarding(link.onboardingUrl),
      onError: (err) =>
        showAlert(
          'Could not open Stripe',
          getServerErrorMessage(err, 'Please try again in a moment.'),
        ),
    });
  }


  return (
    <View style={styles.card}>
      <Text style={styles.title}>{test?.directCharges ? 'Stripe sandbox · direct payments' : 'Stripe sandbox'}</Text>
      <Text style={styles.para}>Practise with a test account. Use Stripe test details only. No real money moves and no meal is sent to the kitchen.</Text>
      {practice.isLoading ? <ActivityIndicator /> : practice.isError ? (
        <Text style={styles.para}>Could not retrieve your test account.</Text>
      ) : !test?.configured ? (
        <Text style={styles.para}>Sandbox setup is pending for {country}. Contact Fe3dr support.</Text>
      ) : test.paid ? (
        <Text style={styles.title}>Practice payment confirmed · {currency} 12.50</Text>
      ) : (
        <>
          {test.ready && <Text style={styles.para}>One sample meal · {currency} 12.50 · Stripe test card</Text>}
          <PrimaryButton
            label={test.ready ? 'Pay for practice order' : test.connected ? 'Continue test onboarding' : 'Set up a test account'}
            loading={runPractice.isPending}
            disabled={runPractice.isPending || practice.isFetching}
            onPress={() => runPractice.mutate(test.ready ? 'checkout' : 'connect')}
          />
        </>
      )}
      <Pressable accessibilityRole="button" onPress={() => void practice.refetch()} style={styles.headerRow}>
        <Text style={styles.para}>Refresh account status</Text>
      </Pressable>
      <Pressable
        onPress={() => setOpen((v) => !v)}
        accessibilityRole="button"
        accessibilityState={{ expanded: open }}
        accessibilityLabel={open ? 'Hide Stripe payouts' : 'Show Stripe payouts'}
      >
        {({ pressed }) => (
          <View style={[styles.headerRow, pressed && { opacity: 0.7 }]}>
            <View style={styles.headerLeft}>
              <Globe size={18} color={theme.colors.ink.soft} />
              <View style={{ flex: 1 }}>
                <Text style={styles.title}>Live Stripe payouts</Text>
                <Text style={styles.caption}>
                  Set up real payouts separately in {currency}. Test details are never promoted.
                </Text>
              </View>
            </View>
            {open ? (
              <ChevronUp size={18} color={theme.colors.ink.muted} />
            ) : (
              <ChevronDown size={18} color={theme.colors.ink.muted} />
            )}
          </View>
        )}
      </Pressable>

      {open ? (
        isLoading ? (
          <View style={styles.loading}>
            <ActivityIndicator size="small" color={theme.colors.ink.muted} />
          </View>
        ) : (
          <View style={styles.body}>
            <Pressable accessibilityRole="button" onPress={() => void refetch()}>
              <Text style={styles.para}>Refresh live status</Text>
            </Pressable>
            {data?.directCharges && (
              <Text style={styles.para}>
                Customers pay your Stripe account directly. Stripe deducts its processing fees. Fe3dr takes no commission.
              </Text>
            )}
            {data?.warning ? (
              <View style={styles.warning}>
                <TriangleAlert size={14} color={theme.colors.ink.soft} />
                <Text style={styles.warningText}>{data.warning}</Text>
              </View>
            ) : null}

            {isError || !data || (data.country && data.country !== country) ? (
              <PrimaryButton label="Retry live status" onPress={() => void refetch()} />
            ) : data.ownerSetup ? (
              <>
                <Text style={styles.para}>The kitchen owner can securely connect an existing Stripe account in the vendor portal. Choose Live in Settings, then return here.</Text>
                <PrimaryButton label="Open Stripe settings" onPress={async () => {
                  await WebBrowser.openBrowserAsync('https://vendors.fe3dr.com/settings?refresh=1');
                  await refetch();
                }} />
              </>
            ) : data.standalone ? (
              !data.directReady ? (
                <Text style={styles.para}>
                  {data.liveBlocker === 'webhook_pending' ? 'Waiting for Stripe payment notifications to be configured.'
                    : 'Live payments are pending. Check Stripe verification or contact Fe3dr support.'}
                </Text>
              ) : connected ? (
                <Text style={styles.statusReadyText}>Existing Stripe account connected · {country === 'NZ' ? 'NZD' : 'AUD'} payments enabled</Text>
              ) : (
                <PrimaryButton label="Enable existing Stripe account" disabled={enable.isPending}
                  loading={enable.isPending} onPress={() => enable.mutate()} />
              )
            ) : !connected && test?.liveConfigured === false ? (
              <Text style={styles.para}>Live onboarding is not enabled for your kitchen yet.</Text>
            ) : !connected ? (
              <>
                <Text style={styles.para}>
                  Stripe verifies your identity and bank account on their own pages. Have your
                  photo ID and bank details ready.
                </Text>
                <PrimaryButton
                  label={busy ? 'Opening Stripe…' : 'Set up live Stripe payouts'}
                  disabled={busy}
                  loading={busy}
                  onPress={onStart}
                />
              </>
            ) : (
              <>
                <View style={ready ? styles.statusReady : styles.statusPending}>
                  {ready ? (
                    <CheckCircle2 size={14} color={theme.colors.success.soft} />
                  ) : (
                    <TriangleAlert size={14} color={theme.colors.ink.soft} />
                  )}
                  <Text style={ready ? styles.statusReadyText : styles.statusPendingText}>
                    {ready ? 'Connected · ready for payouts' : 'Stripe needs more information'}
                  </Text>
                </View>

                <Text style={styles.para}>
                  {ready
                    ? `Your Stripe account${data?.country ? ` (${data.country})` : ''} is verified.`
                    : data?.directCharges && data.chargesEnabled && data.payoutsEnabled
                      ? 'Ask Fe3dr support to check your Stripe account type before accepting direct payments.'
                      : 'Stripe has not finished verifying you yet. Reopen their pages to complete the remaining steps.'}
                </Text>

                {!ready ? (
                  <PrimaryButton
                    label={busy ? 'Opening Stripe…' : 'Continue on Stripe'}
                    disabled={busy}
                    loading={busy}
                    onPress={onResume}
                  />
                ) : null}

              </>
            )}
          </View>
        )
      ) : null}
    </View>
  );
}

function PrimaryButton({
  label,
  onPress,
  disabled,
  loading,
}: {
  label: string;
  onPress: () => void;
  disabled?: boolean;
  loading?: boolean;
}) {
  return (
    <Pressable onPress={onPress} disabled={disabled} accessibilityRole="button" accessibilityLabel={label}>
      {({ pressed }) => (
        <View style={[styles.primaryBtn, disabled && styles.btnDisabled, pressed && { opacity: 0.85 }]}>
          {loading ? <ActivityIndicator size="small" color={theme.colors.paper} /> : null}
          <Text style={styles.primaryBtnText}>{label}</Text>
        </View>
      )}
    </Pressable>
  );
}


const styles = StyleSheet.create({
  card: {
    backgroundColor: theme.colors.paper,
    borderRadius: theme.radius.md,
    padding: theme.spacing[4],
    gap: theme.spacing[2],
    ...theme.shadow[1],
  },
  headerRow: { flexDirection: 'row', alignItems: 'center', gap: theme.spacing[2], minHeight: 44 },
  headerLeft: { flexDirection: 'row', alignItems: 'center', gap: theme.spacing[2], flex: 1 },
  title: { fontFamily: 'Inter-SemiBold', fontSize: 16, color: theme.colors.ink.DEFAULT },
  caption: { fontFamily: 'Inter', fontSize: 13, lineHeight: 18, color: theme.colors.ink.muted, marginTop: 2 },
  loading: { paddingVertical: theme.spacing[4], alignItems: 'center' },
  body: { gap: theme.spacing[3], paddingTop: theme.spacing[2] },
  para: { fontFamily: 'Inter', fontSize: 13, lineHeight: 19, color: theme.colors.ink.soft },
  warning: {
    flexDirection: 'row',
    alignItems: 'flex-start',
    gap: 6,
    backgroundColor: theme.colors.amber.tint,
    borderRadius: theme.radius.DEFAULT,
    padding: theme.spacing[3],
  },
  warningText: { flex: 1, fontFamily: 'Inter', fontSize: 12, lineHeight: 17, color: theme.colors.ink.DEFAULT },
  statusReady: {
    flexDirection: 'row',
    alignItems: 'center',
    alignSelf: 'flex-start',
    gap: 6,
    backgroundColor: theme.colors.success.tint,
    borderRadius: theme.radius.full,
    paddingHorizontal: theme.spacing[3],
    paddingVertical: 6,
  },
  statusReadyText: { fontFamily: 'Inter-SemiBold', fontSize: 12, color: theme.colors.success.soft },
  statusPending: {
    flexDirection: 'row',
    alignItems: 'center',
    alignSelf: 'flex-start',
    gap: 6,
    backgroundColor: theme.colors.amber.tint,
    borderRadius: theme.radius.full,
    paddingHorizontal: theme.spacing[3],
    paddingVertical: 6,
  },
  statusPendingText: { fontFamily: 'Inter-SemiBold', fontSize: 12, color: theme.colors.ink.DEFAULT },
  primaryBtn: {
    minHeight: 48,
    flexDirection: 'row',
    alignItems: 'center',
    justifyContent: 'center',
    gap: 8,
    borderRadius: theme.radius.md,
    backgroundColor: theme.colors.ink.DEFAULT,
    paddingHorizontal: theme.spacing[5],
  },
  primaryBtnText: { fontFamily: 'Inter-SemiBold', fontSize: 15, color: theme.colors.paper },
  btnDisabled: { backgroundColor: theme.colors.mist.strong },
});
