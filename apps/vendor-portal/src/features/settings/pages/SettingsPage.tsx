import { useKitchenCurrency } from '@/shared/hooks/useKitchenMoney';
import { useState, useEffect } from 'react';
import { StripeConnectCard } from './StripeConnectCard';
import { useAuth } from '@/app/providers/AuthProvider';
import { currentKitchen } from '@/shared/services/kitchen-scope';
import { Link } from 'react-router';
import { motion } from 'framer-motion';
import { Bell, Power, Trash2, Banknote, CheckCircle2, XCircle } from 'lucide-react';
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
  const { user, needsOnboarding, logout } = useAuth();
  const scope = [user?.id, currentKitchen()?.id ?? 'own'];
  const settings = useQuery({
    queryKey: ['chef-settings', ...scope],
    queryFn: () => apiClient.get<SettingsData>('/chef/settings'),
    enabled: !needsOnboarding,
    retry: false,
    networkMode: 'always',
  });
  const status = (settings.error as { httpStatus?: number } | null)?.httpStatus;
  if (needsOnboarding || status === 403 || status === 404) {
    return (
      <section className="max-w-xl space-y-4 rounded-xl border border-border bg-card p-6" role="alert">
        <h1 className="page-title">Kitchen access required</h1>
        <p className="break-words">Signed in as {user?.email}. Only owners of a verified kitchen can manage settings and payments.</p>
        <p>Open <strong>Team &amp; Access</strong> above to select your kitchen or join with an invitation. If you already own a kitchen, sign in with the account you used to set it up.</p>
        <div className="flex flex-wrap items-center gap-4">
          <Button onClick={() => void logout()}>Sign out to switch accounts</Button>
          {needsOnboarding && <Link className="text-herb underline" to="/onboarding">Continue kitchen setup</Link>}
        </div>
      </section>
    );
  }
  if (settings.isPending) {
    return <p role="status" className="p-6">Loading kitchen settings…</p>;
  }
  if (settings.isError || !settings.data?.notifications) {
    return (
      <section role="alert" className="max-w-xl space-y-4 rounded-xl border border-border bg-card p-6">
        <h1 className="page-title">Couldn’t load kitchen settings</h1>
        <p>Check your connection and try again.</p>
        <Button isLoading={settings.isFetching} onClick={() => void settings.refetch()}>Try again</Button>
      </section>
    );
  }
  return <KitchenSettings key={scope.join(':')} settings={settings.data} owner={user?.id} />;
}

function KitchenSettings({ settings, owner }: { settings: SettingsData; owner?: string }) {
  const currency = useKitchenCurrency();
  const queryClient = useQueryClient();
  const payoutKey = ['chef-payout', owner, currentKitchen()?.id ?? 'own'];
  const { data: payoutData, isLoading: payoutLoading, isError: payoutFailed, refetch: retryPayout } = useQuery({
    queryKey: payoutKey,
    queryFn: () => apiClient.get<PayoutData>('/chef/payout'),
  });

  const [localSettings, setLocalSettings] = useState<SettingsData>(settings);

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
      queryClient.setQueryData(payoutKey, data);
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
                Auto-accept threshold{currency && ` (${currency})`}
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

      {/* Keep the bank payout flow for markets outside AU and NZ. */}
      {((payoutData?.payoutCountry !== 'AU' && payoutData?.payoutCountry !== 'NZ') || payoutFailed) && !payoutLoading && (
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
        {payoutFailed ? (
          <div role="alert" className="mt-4 space-y-3">
            <p>Couldn’t load payment details.</p>
            <Button variant="outline" onClick={() => void retryPayout()}>Retry payment details</Button>
          </div>
        ) : payoutLoading ? (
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

      )}
      {payoutLoading && <p role="status">Loading payment details…</p>}
      {!payoutFailed && (payoutData?.payoutCountry === 'AU' || payoutData?.payoutCountry === 'NZ') && (
        <StripeConnectCard key={owner + '-' + payoutData.payoutCountry} owner={owner} country={payoutData.payoutCountry} />
      )}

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
