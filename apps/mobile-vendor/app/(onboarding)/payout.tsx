import { StyleSheet, Text, View } from 'react-native';
import { router } from 'expo-router';
import { OnboardingScaffold } from '@homechef/mobile-shared/ui';
import { theme } from '@homechef/mobile-shared/theme';
import { useVendorOnboardingStore } from '../../store/onboarding-store';
import { useCancelOnboarding } from '../../lib/use-cancel-onboarding';
import { getMarket } from '../../lib/market';
import { leaveTo } from '../../lib/navigation';

export default function PayoutStep() {
  const cancelOnboarding = useCancelOnboarding();
  const { setStep, kitchenDetails } = useVendorOnboardingStore();
  const market = getMarket(kitchenDetails.country);
  const stripe = market.payoutRail === 'stripe';
  return (
    <OnboardingScaffold
      onCancel={cancelOnboarding}
      step={6}
      total={7}
      stepName="Payouts"
      title="Set up payouts after approval"
      subtitle="You can submit your application without sharing bank details."
      primaryLabel="Continue"
      onPrimary={() => {
        setStep(7);
        router.push('/(onboarding)/review');
      }}
      onBack={() => {
        setStep(5);
        leaveTo(router, '/(onboarding)/policies');
      }}
    >
      <View style={styles.deferCard}>
        <Text style={styles.deferTitle}>{stripe ? 'Connect Stripe' : 'Add your bank account'} after approval</Text>
        <Text style={styles.deferBody}>
          Open More → Payout once your kitchen is approved. {stripe
            ? 'Stripe verifies your ID and bank account.'
            : 'Enter your bank details there to receive payments.'} Earnings are held until setup is complete.
        </Text>
      </View>
    </OnboardingScaffold>
  );
}

const styles = StyleSheet.create({
  deferCard: {
    backgroundColor: theme.colors.amber.tint,
    borderLeftWidth: 3,
    borderLeftColor: theme.colors.amber.DEFAULT,
    borderRadius: theme.radius.sm,
    paddingHorizontal: theme.spacing[4],
    paddingVertical: theme.spacing[3],
    marginBottom: theme.spacing[4],
  },
  deferTitle: {
    fontFamily: 'Inter-SemiBold',
    fontSize: theme.typography.size.bodySm.size,
    color: theme.colors.ink.DEFAULT,
    marginBottom: 2,
  },
  deferBody: {
    fontFamily: 'Inter',
    fontSize: theme.typography.size.label.size,
    lineHeight: theme.typography.size.label.size * 1.45,
    color: theme.colors.ink.soft,
  },

});
