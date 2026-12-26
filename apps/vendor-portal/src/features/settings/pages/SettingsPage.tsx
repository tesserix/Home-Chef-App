import { useState, useEffect } from 'react';
import { Link } from 'react-router';
import { motion } from 'framer-motion';
import { Bell, Power, Trash2, Banknote, CheckCircle2, XCircle, Globe, ExternalLink } from 'lucide-react';
import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query';
import { toast } from 'sonner';
import { apiClient } from '@/shared/services/api-client';
import { Button } from '@/shared/components/ui/Button';
import { staggerContainer, fadeInUp } from '@/shared/utils/animations';

interface SettingsData {
  notifications: {
    pushNewOrder: boolean;
    pushOrderUpdate: boolean;
    emailDailySummary: boolean;
    emailWeeklyReport: boolean;
    smsNewOrder: boolean;
  };
  autoAcceptOrders: boolean;
  autoAcceptThreshold: number;
  acceptingOrders: boolean;
  authProvider?: string;
}

interface PayoutData {
  payoutMethod: string;
  bankAccountName: string;
  bankAccountNumber: string;
  bankIFSC: string;
  upiId: string;
  stripeConnected?: boolean;
  stripeAccountId?: string;
  paymentProvider?: 'cashfree' | 'stripe';
  payoutCountry?: string;
  panNumber?: string;
  panOnFile?: boolean;
  payoutRegistration?: { state: 'none' | 'pending' | 'verified' | 'failed'; message: string };
}

export default function SettingsPage() {
  const queryClient = useQueryClient();

  const { data: settings, isLoading } = useQuery({
    queryKey: ['chef-settings'],
    queryFn: () => apiClient.get<SettingsData>('/chef/settings'),
  });

  const { data: payoutData, isLoading: payoutLoading } = useQuery({
    queryKey: ['chef-payout'],
    queryFn: () => apiClient.get<PayoutData>('/chef/payout'),
  });

  const [localSettings, setLocalSettings] = useState<SettingsData | null>(null);

  const [payoutForm, setPayoutForm] = useState({
    // UPI is not an accepted payout method (#767) — bank transfer only.
    payoutMethod: 'bank_transfer' as const,
    bankAccountName: '',
    bankAccountNumber: '',
    bankIFSC: '',
    upiId: '',
    panNumber: '',
  });
  const [payoutEditing, setPayoutEditing] = useState(false);

  useEffect(() => {
    if (settings) setLocalSettings(settings);
  }, [settings]);

  useEffect(() => {
    if (payoutData) {
      setPayoutForm({
        // UPI is no longer an accepted payout method (#767): Route settles to a
        // bank account only. The edit form is always bank transfer, even for a
        // legacy chef whose saved method is UPI.
        payoutMethod: 'bank_transfer',
        bankAccountName: payoutData.bankAccountName || '',
        bankAccountNumber: '',  // Don't populate masked value
        bankIFSC: payoutData.bankIFSC || '',
        upiId: '',
        panNumber: '', // Don't populate masked value
      });
    }
  }, [payoutData]);

  const saveMutation = useMutation({
    mutationFn: (data: SettingsData) => apiClient.put('/chef/settings', data),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['chef-settings'] });
      toast.success('Settings saved');
    },
    onError: () => toast.error('Failed to save settings'),
  });

  const payoutMutation = useMutation({
    mutationFn: (data: typeof payoutForm) => apiClient.post<PayoutData>('/chef/payout', data),
    onSuccess: (data) => {
      // Use the response directly — don't refetch, since secrets are stored async
      queryClient.setQueryData(['chef-payout'], data);
      toast.success('Payout details saved');
      setPayoutEditing(false);
    },
    onError: () => toast.error('Failed to save payout details'),
  });


  // Auto open/close by hours. Reads and writes the CHEF PROFILE rather than
  // /chef/settings — the pointer-based PUT /chef/profile touches only this field
  // so it never disturbs the rest of the profile.
  const { data: profile } = useQuery({
    queryKey: ['chef', 'profile', 'auto-schedule'],
    queryFn: () => apiClient.get<{ autoScheduleEnabled?: boolean }>('/chef/profile'),
  });
  const [autoSchedule, setAutoSchedule] = useState(false);
  useEffect(() => {
    if (profile) setAutoSchedule(profile.autoScheduleEnabled ?? false);
  }, [profile]);
  const saveAutoSchedule = useMutation({
    mutationFn: (value: boolean) => apiClient.put('/chef/profile', { autoScheduleEnabled: value }),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ['chef', 'profile', 'auto-schedule'] });
    },
  });

  if (isLoading || !localSettings) {
    return (
      <div className="flex h-64 items-center justify-center">
        <div className="h-8 w-8 animate-spin rounded-full border-4 border-herb border-t-transparent" />
      </div>
    );
  }

  const toggleNotification = (key: keyof SettingsData['notifications']) => {
    setLocalSettings({
      ...localSettings,
      notifications: {
        ...localSettings.notifications,
        [key]: !localSettings.notifications[key],
      },
    });
  };

  return (
    <motion.div variants={staggerContainer} initial="hidden" animate="visible" className="space-y-6">
      <motion.div variants={fadeInUp} className="page-header">
        <h1 className="page-title">Settings</h1>
        <p className="page-description">Manage your chef preferences</p>
      </motion.div>

      {/* Accepting Orders */}
      <motion.div variants={fadeInUp} className="rounded-xl border border-mist bg-bone p-6">
        <div className="flex items-center gap-3">
          <Power className="h-5 w-5 text-herb" />
          <h2 className="text-lg font-semibold text-ink">Order Acceptance</h2>
        </div>
        <div className="mt-4 space-y-4">
          <ToggleRow
            label="Accepting Orders"
            description="Master toggle - turn off to stop receiving new orders"
            checked={localSettings.acceptingOrders}
            onChange={() =>
              setLocalSettings({ ...localSettings, acceptingOrders: !localSettings.acceptingOrders })
            }
          />
          {/* Auto open/close lives on the CHEF PROFILE, not /chef/settings, so
              it saves immediately via its own pointer-based PUT rather than
              riding along with the Save button — mixing it into localSettings
              would post it to an endpoint that does not know the field. */}
          <ToggleRow
            label="Auto open/close by hours"
            description="Open and close your kitchen automatically to match your operating hours"
            checked={autoSchedule}
            onChange={() => {
              const next = !autoSchedule;
              setAutoSchedule(next); // optimistic: the switch must feel instant
              saveAutoSchedule.mutate(next, {
                onError: () => {
                  setAutoSchedule(!next);
                  toast.error("Couldn't change auto open/close. Please try again.");
                },
              });
            }}
          />
          <ToggleRow
            label="Auto-accept Orders"
            description="Automatically accept orders below a threshold"
            checked={localSettings.autoAcceptOrders}
            onChange={() =>
              setLocalSettings({ ...localSettings, autoAcceptOrders: !localSettings.autoAcceptOrders })
            }
          />
          {localSettings.autoAcceptOrders && (
            <div className="ml-8">
              <label htmlFor="settings-auto-accept-threshold" className="block text-sm font-medium text-ink-soft">
                Auto-accept threshold (₹)
              </label>
              <input
                id="settings-auto-accept-threshold"
                type="number"
                inputMode="numeric"
                min={0}
                value={localSettings.autoAcceptThreshold}
                onChange={(e) =>
                  setLocalSettings({
                    ...localSettings,
                    autoAcceptThreshold: Number(e.target.value),
                  })
                }
                className="mt-1 w-32 rounded-lg border border-mist-strong px-3 py-2 text-sm focus:border-herb focus:outline-none focus:ring-2 focus:ring-herb/20"
              />
              <p className="mt-1 text-xs text-ink-muted">
                Orders under this amount will be auto-accepted
              </p>
            </div>
          )}
        </div>
      </motion.div>

      {/* Notifications */}
      <motion.div variants={fadeInUp} className="rounded-xl border border-mist bg-bone p-6">
        <div className="flex items-center gap-3">
          <Bell className="h-5 w-5 text-herb" />
          <h2 className="text-lg font-semibold text-ink">Notifications</h2>
        </div>
        <div className="mt-4 space-y-4">
          <h3 className="text-sm font-medium text-ink-muted">Push Notifications</h3>
          <ToggleRow
            label="New order alerts"
            description="Get notified when a new order comes in"
            checked={localSettings.notifications.pushNewOrder}
            onChange={() => toggleNotification('pushNewOrder')}
          />
          <ToggleRow
            label="Order updates"
            description="Notifications for order status changes"
            checked={localSettings.notifications.pushOrderUpdate}
            onChange={() => toggleNotification('pushOrderUpdate')}
          />
          <div className="border-t border-mist pt-4">
            <h3 className="text-sm font-medium text-ink-muted">Email</h3>
          </div>
          <ToggleRow
            label="Daily summary"
            description="Receive a daily email with order and earnings summary"
            checked={localSettings.notifications.emailDailySummary}
            onChange={() => toggleNotification('emailDailySummary')}
          />
          <ToggleRow
            label="Weekly report"
            description="Weekly performance report with analytics"
            checked={localSettings.notifications.emailWeeklyReport}
            onChange={() => toggleNotification('emailWeeklyReport')}
          />
          <div className="border-t border-mist pt-4">
            <h3 className="text-sm font-medium text-ink-muted">SMS</h3>
          </div>
          <ToggleRow
            label="New order SMS"
            description="Get an SMS for each new order"
            checked={localSettings.notifications.smsNewOrder}
            onChange={() => toggleNotification('smsNewOrder')}
          />
        </div>
      </motion.div>

      {/* Payout Details */}
      <motion.div variants={fadeInUp} className="rounded-xl border border-mist bg-bone p-6">
        <div className="flex items-center justify-between">
          <div className="flex items-center gap-3">
            <Banknote className="h-5 w-5 text-herb" />
            <h2 className="text-lg font-semibold text-ink">Payout Details</h2>
          </div>
          {/* The server owns the wording (#1082) — a raw Cashfree status must
              never be interpreted here, least of all as "in progress" when the
              registration has actually failed. */}
          {payoutData?.payoutRegistration?.state === 'verified' ? (
            <span className="flex items-center gap-1.5 rounded-full bg-herb-tint px-3 py-1 text-xs font-medium text-herb">
              <CheckCircle2 className="h-3.5 w-3.5" />
              {payoutData.payoutRegistration.message}
            </span>
          ) : payoutData?.payoutRegistration &&
            payoutData.payoutRegistration.state !== 'none' ? (
            <span className="flex items-center gap-1.5 rounded-full bg-amber-tint px-3 py-1 text-xs font-medium text-amber">
              <XCircle className="h-3.5 w-3.5" />
              {payoutData.payoutRegistration.message}
            </span>
          ) : null}
        </div>
        {payoutLoading ? (
          <div className="mt-4 flex items-center justify-center py-8">
            <div className="h-6 w-6 animate-spin rounded-full border-2 border-herb border-t-transparent" />
          </div>
        ) : !payoutEditing && payoutData?.payoutMethod ? (
          <div className="mt-4 space-y-3">
            {payoutData.payoutMethod === 'bank_transfer' ? (
              <>
                <div className="flex justify-between text-sm">
                  <span className="text-ink-muted">Method</span>
                  <span className="font-medium text-ink">Bank Transfer</span>
                </div>
                <div className="flex justify-between text-sm">
                  <span className="text-ink-muted">Account Holder</span>
                  <span className="font-medium text-ink">{payoutData.bankAccountName}</span>
                </div>
                <div className="flex justify-between text-sm">
                  <span className="text-ink-muted">Account Number</span>
                  <span className="font-medium text-ink">{payoutData.bankAccountNumber}</span>
                </div>
                <div className="flex justify-between text-sm">
                  <span className="text-ink-muted">IFSC Code</span>
                  <span className="font-medium text-ink">{payoutData.bankIFSC}</span>
                </div>
                <div className="flex justify-between text-sm">
                  <span className="text-ink-muted">PAN</span>
                  <span className="font-medium text-ink">
                    {payoutData.panOnFile ? payoutData.panNumber : 'Not provided'}
                  </span>
                </div>
                {!payoutData.panOnFile ? (
                  <div className="rounded-lg border border-amber/40 bg-amber-tint p-3 text-sm text-ink-soft">
                    Add your PAN to complete bank verification — it&apos;s needed
                    before order money can settle directly to your account.
                  </div>
                ) : null}
              </>
            ) : (
              // Legacy UPI row (#767): UPI can no longer be paid on Route. Nudge
              // the chef to add a bank account so they aren't silently unpayable.
              <div className="rounded-lg border border-amber/40 bg-amber-tint p-3 text-sm text-ink-soft">
                UPI payouts are no longer supported. Add a bank account below to
                receive your payouts.
              </div>
            )}
            <Button
              size="sm"
              variant="outline"
              className="mt-2"
              onClick={() => setPayoutEditing(true)}
            >
              Edit
            </Button>
          </div>
        ) : !payoutEditing ? (
          <div className="mt-4">
            <p className="text-sm text-ink-muted">No payout details configured yet.</p>
            <Button
              size="sm"
              className="mt-3"
              onClick={() => setPayoutEditing(true)}
            >
              Set Up Payouts
            </Button>
          </div>
        ) : (
          <div className="mt-4 max-w-md space-y-4">
            <p className="text-sm text-ink-muted">
              Payouts are sent by bank transfer (NEFT/IMPS) to the account below.
            </p>

            <div className="space-y-4">
                <div>
                  <label htmlFor="payout-bank-name" className="block text-sm font-medium text-ink-soft">Account Holder Name</label>
                  <input
                    id="payout-bank-name"
                    type="text"
                    autoComplete="name"
                    value={payoutForm.bankAccountName}
                    onChange={(e) => setPayoutForm({ ...payoutForm, bankAccountName: e.target.value })}
                    placeholder="Name as on bank account"
                    className="mt-1 w-full rounded-lg border border-mist-strong px-3 py-2 text-sm focus:border-herb focus:outline-none focus:ring-2 focus:ring-herb/20"
                  />
                </div>
                <div>
                  <label htmlFor="payout-bank-number" className="block text-sm font-medium text-ink-soft">Account Number</label>
                  <input
                    id="payout-bank-number"
                    type="text"
                    inputMode="numeric"
                    value={payoutForm.bankAccountNumber}
                    onChange={(e) => setPayoutForm({ ...payoutForm, bankAccountNumber: e.target.value })}
                    placeholder="Enter account number"
                    className="mt-1 w-full rounded-lg border border-mist-strong px-3 py-2 text-sm focus:border-herb focus:outline-none focus:ring-2 focus:ring-herb/20"
                  />
                </div>
                <div>
                  <label htmlFor="payout-bank-ifsc" className="block text-sm font-medium text-ink-soft">IFSC Code</label>
                  <input
                    id="payout-bank-ifsc"
                    type="text"
                    value={payoutForm.bankIFSC}
                    onChange={(e) => setPayoutForm({ ...payoutForm, bankIFSC: e.target.value.toUpperCase() })}
                    placeholder="e.g. SBIN0001234"
                    className="mt-1 w-full rounded-lg border border-mist-strong px-3 py-2 text-sm focus:border-herb focus:outline-none focus:ring-2 focus:ring-herb/20"
                  />
                </div>
                <div>
                  <label htmlFor="payout-pan" className="block text-sm font-medium text-ink-soft">PAN</label>
                  <input
                    id="payout-pan"
                    type="text"
                    maxLength={10}
                    value={payoutForm.panNumber}
                    onChange={(e) => setPayoutForm({ ...payoutForm, panNumber: e.target.value.toUpperCase() })}
                    placeholder={payoutData?.panOnFile ? `On file (${payoutData.panNumber})` : 'e.g. ABCDE1234F'}
                    className="mt-1 w-full rounded-lg border border-mist-strong px-3 py-2 text-sm focus:border-herb focus:outline-none focus:ring-2 focus:ring-herb/20"
                  />
                  <p className="mt-1 text-xs text-ink-muted">
                    Needed once for bank verification (KYC) so order money can
                    settle directly to your account.
                  </p>
                </div>
              </div>

            <div className="flex gap-2">
              <Button
                size="sm"
                onClick={() => payoutMutation.mutate(payoutForm)}
                isLoading={payoutMutation.isPending}
              >
                Save
              </Button>
              <Button
                size="sm"
                variant="outline"
                onClick={() => {
                  setPayoutEditing(false);
                  if (payoutData) {
                    setPayoutForm({
                      payoutMethod: 'bank_transfer',
                      bankAccountName: payoutData.bankAccountName || '',
                      bankAccountNumber: '',
                      bankIFSC: payoutData.bankIFSC || '',
                      upiId: '',
                      panNumber: '',
                    });
                  }
                }}
              >
                Cancel
              </Button>
            </div>
          </div>
        )}
      </motion.div>

      {/* Stripe Connect — international payouts. Lives alongside Cashfree so
          chefs in any country can get paid: a Stripe-onboarded chef is charged
          through Stripe at checkout, everyone else through Cashfree. */}
      <StripeConnectCard />

      {/* Danger Zone */}
      <motion.div variants={fadeInUp} className="rounded-xl border border-paprika/30 bg-bone p-6">
        <div className="flex items-center gap-3">
          <Trash2 className="h-5 w-5 text-paprika" />
          <h2 className="text-lg font-semibold text-paprika">Danger Zone</h2>
        </div>
        {/* This was a stub that toasted "not available in demo mode" — in
            production, at a chef who was trying to stop trading. The endpoints
            (/chef/me/deactivate, /chef/me/delete) have existed all along and
            mobile has used them since store submission. */}
        <p className="mt-2 text-sm text-ink-soft">
          Pause your kitchen to hide it from customers and stop new orders — reversible, and
          nothing is deleted. Deleting your account is separate, and starts a retention clock.
        </p>
        <Button asChild variant="danger" size="sm" className="mt-4">
          <Link to="/account">Pause or delete account</Link>
        </Button>
      </motion.div>

      {/* Save Button */}
      <motion.div variants={fadeInUp} className="flex justify-end">
        <Button
          size="lg"
          onClick={() => saveMutation.mutate(localSettings)}
          isLoading={saveMutation.isPending}
        >
          Save Settings
        </Button>
      </motion.div>
    </motion.div>
  );
}

function ToggleRow({
  label,
  description,
  checked,
  onChange,
}: {
  label: string;
  description: string;
  checked: boolean;
  onChange: () => void;
}) {
  return (
    <div className="flex items-center justify-between">
      <div>
        <p className="text-sm font-medium text-ink">{label}</p>
        <p className="text-xs text-ink-muted">{description}</p>
      </div>
      <button
        type="button"
        role="switch"
        aria-checked={checked}
        aria-label={label}
        onClick={onChange}
        className={`relative inline-flex h-6 w-11 items-center rounded-full transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-offset-2 ${
          checked ? 'bg-herb' : 'bg-mist'
        }`}
      >
        <span
          className={`inline-block h-4 w-4 rounded-full bg-bone transition-transform ${
            checked ? 'translate-x-6' : 'translate-x-1'
          }`}
        />
      </button>
    </div>
  );
}


interface StripeStatus {
  directCharges?: boolean;
  directReady?: boolean;
  connected: boolean;
  accountId: string;
  chargesEnabled: boolean;
  payoutsEnabled: boolean;
  detailsSubmitted: boolean;
  country: string;
  paymentProvider?: 'cashfree' | 'stripe';
  warning?: string;
}

function StripeConnectCard() {
  const queryClient = useQueryClient();

  const { data, isLoading, refetch } = useQuery({
    queryKey: ['chef-stripe-status'],
    queryFn: () => apiClient.get<StripeStatus>('/chef/stripe/status'),
    // Poll once a minute while onboarding is in progress so the UI reflects
    // completion without requiring a manual refresh.
    refetchInterval: (q) => {
      const d = q.state.data as StripeStatus | undefined;
      if (d?.connected && !d.chargesEnabled) return 60_000;
      return false;
    },
  });

  // After Stripe redirects the chef back with ?done=1 or ?refresh=1, clear
  // the query string and refetch status so the UI updates immediately.
  useEffect(() => {
    const params = new URLSearchParams(window.location.search);
    if (params.get('done') === '1' || params.get('refresh') === '1') {
      refetch();
      params.delete('done');
      params.delete('refresh');
      const next = params.toString();
      const url = window.location.pathname + (next ? '?' + next : '');
      window.history.replaceState(null, '', url);
    }
  }, [refetch]);

  const connectMutation = useMutation({
    mutationFn: (c: string) =>
      apiClient.post<{ accountId: string; onboardingUrl: string; country: string }>(
        '/chef/stripe/connect',
        { country: c }
      ),
    onSuccess: (res) => {
      window.location.href = res.onboardingUrl;
    },
    onError: () => toast.error('Failed to start Stripe onboarding'),
  });

  const resumeMutation = useMutation({
    mutationFn: () =>
      apiClient.post<{ onboardingUrl: string }>('/chef/stripe/onboarding-link', {}),
    onSuccess: (res) => {
      window.location.href = res.onboardingUrl;
    },
    onError: () => toast.error('Failed to resume onboarding'),
  });

  const switchProviderMutation = useMutation({
    mutationFn: (provider: 'cashfree' | 'stripe') =>
      apiClient.put<{ paymentProvider: string }>('/chef/payment-provider', { provider }),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['chef-stripe-status'] });
      queryClient.invalidateQueries({ queryKey: ['chef-payout'] });
      toast.success('Payment provider updated');
    },
    onError: (err: unknown) => {
      const msg = err instanceof Error ? err.message : 'Failed to update provider';
      toast.error(msg);
    },
  });

  if (!isLoading && data?.country !== 'AU' && data?.country !== 'NZ') return null;
  const ready = Boolean(data?.connected && data.chargesEnabled && data.payoutsEnabled && (!data.directCharges || data.directReady));
  const activeProvider = data?.paymentProvider ?? 'cashfree';

  return (
    <motion.div variants={fadeInUp} className="rounded-xl border border-mist bg-bone p-6">
      <div className="flex items-center justify-between">
        <div className="flex items-center gap-3">
          <Globe className="h-5 w-5 text-herb" />
          <div>
            <h2 className="text-lg font-semibold text-ink">Stripe payments</h2>
            <p className="text-xs text-ink-muted">
              Pickup and kitchen delivery in Australia and New Zealand.
            </p>
          </div>
        </div>
        {data?.connected ? (
          ready ? (
            <span className="flex items-center gap-1.5 rounded-full bg-herb-tint px-3 py-1 text-xs font-medium text-herb">
              <CheckCircle2 className="h-3.5 w-3.5" /> Connected
            </span>
          ) : (
            <span className="flex items-center gap-1.5 rounded-full bg-amber-tint px-3 py-1 text-xs font-medium text-amber">
              <XCircle className="h-3.5 w-3.5" /> Action Required
            </span>
          )
        ) : null}
      </div>

      {data?.country && <DirectPractice country={data.country} />}

      {data?.directCharges && (
        <p className="mt-4 text-sm text-ink">
          Customers pay your Stripe account directly. Stripe deducts its fees. Fe3dr takes no commission.
        </p>
      )}
      {!data?.directCharges && data?.connected && (data.country === "AU" || data.country === "NZ") && (
        <StripeCredentialForm key={data.accountId} accountId={data.accountId} />
      )}
      {isLoading ? (
        <div className="mt-4 flex items-center justify-center py-8">
          <div className="h-6 w-6 animate-spin rounded-full border-2 border-herb border-t-transparent" />
        </div>
      ) : !data?.connected ? (
        <div className="mt-4 space-y-3">
          <p className="text-sm text-ink-soft">
            Accept payments and receive payouts in your local currency. Stripe handles KYC and bank
            verification on their hosted pages.
          </p>
          <p className="text-sm text-ink">Registered country · {data?.country}</p>
          <Button
            size="sm"
            onClick={() => connectMutation.mutate(data?.country ?? '')}
            isLoading={connectMutation.isPending}
          >
            Connect with Stripe
            <ExternalLink className="ml-1 h-3.5 w-3.5" />
          </Button>
        </div>
      ) : (
        <div className="mt-4 space-y-3">
          <div className="grid grid-cols-2 gap-3 text-sm">
            <div className="rounded-lg border border-mist bg-paper px-3 py-2">
              <p className="text-xs text-ink-muted">Country</p>
              <p className="font-medium text-ink">{data.country || '—'}</p>
            </div>
            <div className="rounded-lg border border-mist bg-paper px-3 py-2">
              <p className="text-xs text-ink-muted">Charges</p>
              <p className={`font-medium ${data.chargesEnabled ? 'text-herb' : 'text-amber'}`}>
                {data.chargesEnabled ? 'Enabled' : 'Pending'}
              </p>
            </div>
            <div className="rounded-lg border border-mist bg-paper px-3 py-2">
              <p className="text-xs text-ink-muted">Payouts</p>
              <p className={`font-medium ${data.payoutsEnabled ? 'text-herb' : 'text-amber'}`}>
                {data.payoutsEnabled ? 'Enabled' : 'Pending'}
              </p>
            </div>
            <div className="rounded-lg border border-mist bg-paper px-3 py-2">
              <p className="text-xs text-ink-muted">Details Submitted</p>
              <p className={`font-medium ${data.detailsSubmitted ? 'text-herb' : 'text-amber'}`}>
                {data.detailsSubmitted ? 'Yes' : 'No'}
              </p>
            </div>
          </div>

          {data.warning && (
            <div className="rounded-lg border border-amber/30 bg-amber-tint px-3 py-2 text-xs text-amber">
              {data.warning}
            </div>
          )}

          {!ready && (
            <div className="flex items-start gap-2 rounded-lg border border-amber/30 bg-amber-tint px-3 py-2 text-xs text-amber">
              <span>
                {data.directCharges && data.chargesEnabled && data.payoutsEnabled
                  ? 'Ask support to check that this account can accept direct payments.'
                  : 'Resume Stripe onboarding to finish verification.'}
              </span>
            </div>
          )}

          <div className="flex flex-wrap gap-2">
            {!ready && (
              <Button
                size="sm"
                onClick={() => resumeMutation.mutate()}
                isLoading={resumeMutation.isPending}
              >
                Resume Onboarding
                <ExternalLink className="ml-1 h-3.5 w-3.5" />
              </Button>
            )}
            {ready && activeProvider !== 'stripe' && (
              <Button
                size="sm"
                variant="outline"
                onClick={() => switchProviderMutation.mutate('stripe')}
                isLoading={switchProviderMutation.isPending}
              >
                Make Stripe My Primary Gateway
              </Button>
            )}
            {!data.directCharges && activeProvider === 'stripe' && (
              <Button
                size="sm"
                variant="outline"
                onClick={() => switchProviderMutation.mutate('cashfree')}
                isLoading={switchProviderMutation.isPending}
              >
                Switch Back to Cashfree
              </Button>
            )}
            <Button size="sm" variant="outline" onClick={() => refetch()}>
              Refresh Status
            </Button>
          </div>

          <p className="text-xs text-ink-muted">
            Active gateway for your orders:{' '}
            <span className="font-medium text-ink-soft">
              {activeProvider === 'stripe' ? 'Stripe' : 'Cashfree'}
            </span>
          </p>
        </div>
      )}
    </motion.div>
  );
}

interface PracticeStatus {
  directCharges: boolean;
  configured: boolean;
  country: string;
  connected?: boolean;
  ready?: boolean;
  paid?: boolean;
  onboardingUrl?: string;
}

function DirectPractice({ country }: { country: string }) {
  const practice = useQuery({
    queryKey: ['chef-stripe-practice', country],
    queryFn: () => apiClient.get<PracticeStatus>('/chef/stripe/sandbox'),
    refetchOnMount: 'always',
    retry: false,
  });
  const start = useMutation({
    mutationFn: (action: 'connect' | 'checkout') =>
      apiClient.post<PracticeStatus>('/chef/stripe/sandbox/' + action, {}),
    onSuccess: (result) => {
      if (result.onboardingUrl?.startsWith('https://connect.stripe.com/')) {
        window.location.assign(result.onboardingUrl);
      } else {
        void practice.refetch();
      }
    },
    onError: () => toast.error('Practice checkout failed. Refresh your Stripe status and try again.'),
  });
  const test = practice.data;
  if (!test?.directCharges || test.country !== country) return null;
  const amount = country === 'NZ' ? 'NZD 12.50' : 'AUD 12.50';
  return (
    <section className="mt-4 space-y-2 rounded-lg border border-mist bg-paper p-4 text-sm">
      <h3 className="font-semibold text-ink">Test direct payments</h3>
      <p className="text-ink-soft">Use Stripe test details only. This sample meal won’t create a kitchen order or move real money.</p>
      {!test.configured ? (
        <p>Stripe sandbox setup is pending for {country}.</p>
      ) : test.paid ? (
        <p className="text-herb">Practice payment confirmed · {amount}</p>
      ) : (
        <Button size="sm" isLoading={start.isPending || practice.isFetching}
          onClick={() => start.mutate(test.ready ? 'checkout' : 'connect')}>
          {test.ready ? 'Pay ' + amount + ' with a test card' : test.connected ? 'Resume test onboarding' : 'Connect a test account'}
        </Button>
      )}
    </section>
  );
}

function StripeCredentialForm({ accountId }: { accountId: string }) {
  const [saving, setSaving] = useState(false);
  const { data, refetch } = useQuery({
    queryKey: ['stripe-credentials', accountId],
    queryFn: () => apiClient.get<{ configured: boolean; mode: 'test' | 'live' }>('/chef/stripe/credentials'),
    retry: false,
    gcTime: 0,
  });
  if (!data) return null;
  return (
    <details className="mt-4 rounded-xl border border-mist p-4">
      <summary className="cursor-pointer text-sm font-semibold">
        Optional Stripe key · {data.mode === 'test' ? 'Sandbox' : 'Live'} · {data.configured ? 'Saved' : 'Not set'}
      </summary>
      <p className="my-3 text-sm text-ink-soft">
        Connect handles checkout and payouts without a key. To verify and store a separate account credential,
        use a restricted key with account read access only. Never enter a full secret key.
      </p>
      <form autoComplete="off" onSubmit={async (event) => {
        event.preventDefault();
        if (saving) return;
        const form = event.currentTarget;
        const secretKey = String(new FormData(form).get('secretKey') ?? '').trim();
        form.reset();
        setSaving(true);
        try {
          await apiClient.put('/chef/stripe/credentials', { secretKey });
          await refetch();
          toast.success('Stripe account verified and key encrypted.');
        } catch {
          toast.error('Could not save this key. Check the account, permissions and payment mode.');
        } finally {
          setSaving(false);
        }
      }}>
        <label className="block text-sm font-medium">
          Restricted key for {accountId}
          <input type="password" name="secretKey" required autoComplete="new-password" spellCheck={false}
            disabled={saving} placeholder={'rk_' + data.mode + '_…'} maxLength={512}
            pattern={'rk_' + data.mode + '_[a-zA-Z0-9]{16,}'}
            className="mt-2 block w-full rounded-lg border border-mist p-3" />
        </label>
        <button type="submit" disabled={saving} className="mt-3 rounded-lg bg-herb px-4 py-3 text-sm font-semibold text-white">
          {saving ? 'Verifying…' : data.configured ? 'Verify and replace key' : 'Verify and save key'}
        </button>
      </form>
    </details>
  );
}
