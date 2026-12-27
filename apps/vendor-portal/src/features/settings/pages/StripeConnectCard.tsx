import { useEffect, useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { toast } from 'sonner';
import { Globe } from 'lucide-react';
import { apiClient } from '@/shared/services/api-client';
import { currentKitchen } from '@/shared/services/kitchen-scope';
import { Button } from '@/shared/components/ui/Button';

type Environment = 'sandbox' | 'live';
interface Status {
  country: string;
  legacyAccountId?: string;
  ownerSetup?: boolean;
  accountId?: string;
  kitchenName?: string;
  kitchenId?: string;
  directCharges?: boolean;
  connected?: boolean;
  liveAvailable?: boolean;
  standalone?: boolean;
  liveBlocker?: string;
  chargesEnabled?: boolean;
  payoutsEnabled?: boolean;
  detailsSubmitted?: boolean;
  directReady?: boolean;
  paymentProvider?: string;
  warning?: string;
  configured?: boolean;
  paid?: boolean;
  ready?: boolean;
  onboardingUrl?: string;
}

const pending: Record<string, string> = {
  merchant_mismatch: 'The registered merchant does not match this kitchen. Contact support.',
  merchant_unavailable: 'Check your Stripe account verification and payment permissions.',
  test_kitchen: 'This kitchen is in test mode. Ask an administrator to restore live access.',
  market_pending: 'Live direct payments are not enabled for this market yet. You can still test in Sandbox.',
  provider_disabled: 'Live Stripe payments have been paused for this market. Contact Fe3dr support.',
  webhook_pending: 'Fe3dr needs to finish setting up live Stripe payment notifications.',
  credentials_pending: 'Fe3dr needs to finish connecting live Stripe for this market.',
};

function initialEnvironment(key: string): Environment {
  const params = new URLSearchParams(window.location.search);
  if (params.has('sandbox')) return 'sandbox';
  if (params.has('done') || params.has('refresh')) return 'live';
  return sessionStorage.getItem(key) === 'live' ? 'live' : 'sandbox';
}

export function StripeConnectCard({ country, owner = 'self' }: { country: string; owner?: string }) {
  const client = useQueryClient();
  const key = ['stripe-workspace', owner, currentKitchen()?.id ?? 'own', country].join('.');
  const [environment, select] = useState<Environment>(() => initialEnvironment(key));
  const sandbox = environment === 'sandbox';
  const amount = country === 'NZ' ? 'NZD 12.50' : 'AUD 12.50';
  useEffect(() => {
    sessionStorage.setItem(key, environment);
    const url = new URL(window.location.href);
    for (const param of ['sandbox', 'done', 'refresh']) url.searchParams.delete(param);
    if (url.href !== window.location.href) window.history.replaceState(window.history.state, '', url);
  }, [environment, key]);

  const status = useQuery({
    queryKey: [key, environment],
    queryFn: () => apiClient.get<Status>(sandbox ? '/chef/stripe/sandbox' : '/chef/stripe/status?environment=live'),
    retry: false,
    gcTime: 0,
    refetchOnMount: 'always',
    refetchInterval: q => q.state.data?.connected && !(sandbox ? q.state.data.ready : q.state.data.directReady) ? 60000 : false,
  });
  const action = useMutation({
    mutationFn: async (kind: 'connect' | 'checkout' | 'resume' | 'activate') => {
      if (kind === 'activate') {
        await apiClient.put('/chef/payment-provider?environment=live', status.data?.standalone ? { provider: 'stripe', standalone: true } : { provider: 'stripe' });
        return;
      }
      const result = sandbox
        ? await apiClient.post<Status>('/chef/stripe/sandbox/' + kind, {})
        : await apiClient.post<Status>(kind === 'resume' ? '/chef/stripe/onboarding-link?environment=live' : '/chef/stripe/connect?environment=live', { country });
      if (kind === 'checkout') {
        if (!result.paid) throw new Error('Unconfirmed payment');
        return;
      }
      if (!result.onboardingUrl?.startsWith('https://connect.stripe.com/')) throw new Error('Invalid Stripe link');
      window.location.assign(result.onboardingUrl);
    },
    onSettled: async () => {
      await status.refetch();
      if (!sandbox) void client.invalidateQueries({ queryKey: ['chef-payout'] });
    },
  });
  const data = status.data;
  const busy = action.isPending || status.isFetching;
  function content() {
    if (status.isLoading) return <p>Checking Stripe…</p>;
    if (status.isError || !data || data.country !== country) return <p>Could not verify this kitchen’s Stripe status. Refresh to try again.</p>;
    if (sandbox) {
      if (!data.configured || !data.directCharges) return <p>Sandbox direct payments are unavailable for {country}.</p>;
      if (data.paid) return <p className="font-medium text-herb">Practice payment confirmed · {amount}</p>;
      return <Button size="sm" isLoading={busy} onClick={() => action.mutate(data.ready ? 'checkout' : 'connect')}>
        {data.ready ? 'Pay ' + amount + ' with a test card' : data.connected ? 'Resume test onboarding' : 'Connect a test account'}
      </Button>;
    }
    if (data.ownerSetup && data.kitchenId && (country === 'AU' || country === 'NZ')) {
      return <MerchantSetup key={data.kitchenId} kitchenId={data.kitchenId} name={data.kitchenName}
        country={country} account={data.accountId} refresh={() => void status.refetch()} />;
    }
    if (!data.liveAvailable || !data.directCharges || data.liveBlocker) {
      return <>
        <p>{pending[data.liveBlocker ?? ''] ?? 'Live Stripe setup is pending. Contact Fe3dr support.'}</p>
        {data.legacyAccountId && <StripeCredentialForm key={data.legacyAccountId} accountId={data.legacyAccountId} />}
      </>;
    }
    if (data.warning) return <p>Stripe could not verify your account. Refresh before continuing.</p>;
    if (data.standalone) {
      if (!data.directReady) return <p>Refresh to verify your existing account.</p>;
      if (data.connected) return <p className="text-herb">Connected · Customers pay your Stripe account directly in {country === 'NZ' ? 'NZD' : 'AUD'}. Stripe fees apply.</p>;
      return <>
        <p>Enable live {country === 'NZ' ? 'NZD' : 'AUD'} card payments for this kitchen. Stripe pays your bank directly. Fe3dr takes no commission.</p>
        <Button size="sm" isLoading={busy} onClick={() => action.mutate('activate')}>Enable existing Stripe account</Button>
      </>;
    }
    if (!data.connected) return <Button size="sm" isLoading={busy} onClick={() => action.mutate('connect')}>Connect live Stripe account</Button>;
    const ready = data.directReady && data.chargesEnabled && data.payoutsEnabled && data.detailsSubmitted;
    return <>
      <dl className="grid gap-2 sm:grid-cols-3">
        {Object.entries({ 'Details submitted': data.detailsSubmitted, Charges: data.chargesEnabled, Payouts: data.payoutsEnabled }).map(([label, enabled]) =>
          <div key={label}><dt className="text-ink-muted">{label}</dt><dd className="font-medium">{enabled ? 'Yes' : 'Pending'}</dd></div>)}
      </dl>
      {ready ? data.paymentProvider === 'stripe'
        ? <p className="text-herb">Live Stripe connected. Customers pay your account directly. Stripe processing fees apply.</p>
        : <Button size="sm" isLoading={busy} onClick={() => action.mutate('activate')}>Use Stripe for live orders</Button>
        : data.chargesEnabled && data.payoutsEnabled && !data.directReady
          ? <p>Contact Fe3dr support to review this account for direct payments.</p>
          : <Button size="sm" isLoading={busy} onClick={() => action.mutate('resume')}>Resume live onboarding</Button>}
    </>;
  }

  return (
    <section aria-label="Stripe payments" className="space-y-4 rounded-xl border border-mist bg-bone p-6 text-sm text-ink">
      <div className="flex items-center gap-3">
        <Globe className="h-5 w-5 text-herb" />
        <h2 className="text-lg font-semibold">Stripe payments · {country}</h2>
      </div>
      <div role="group" aria-label="Stripe environment" className="inline-flex rounded-lg border border-mist bg-paper p-1">
        {(['sandbox', 'live'] as const).map(mode =>
          <button key={mode} type="button" disabled={action.isPending} aria-pressed={environment === mode}
            className="rounded-md px-5 py-2 font-medium aria-pressed:bg-herb aria-pressed:text-white focus-visible:ring-2 focus-visible:ring-herb"
            onClick={() => { action.reset(); select(mode); }}>
            {mode === 'sandbox' ? 'Sandbox' : 'Live'}
          </button>)}
      </div>
      <p className="text-ink-soft">Switching views keeps your public checkout unchanged.</p>
      <div aria-live="polite" className="space-y-3 rounded-lg border border-mist bg-paper p-4">
        <p className="font-semibold">{sandbox ? 'Sandbox · Test payments only' : 'Live · Real payments'}</p>
        <p className="text-ink-soft">{sandbox
          ? 'Use Stripe test details. The sample payment creates no customer order, delivery or payout.'
          : data?.standalone ? 'Your existing Stripe account' : 'Use your business details for live verification. Stripe handles identity and bank checks.'}</p>
        {content()}
        {action.isError && <p role="alert">{sandbox ? 'Test action failed. Check your test account and try again.' : 'Live setup could not continue. Refresh your status or contact support.'}</p>}
        <button type="button" disabled={busy} className="block font-medium text-herb underline" onClick={() => { action.reset(); void status.refetch(); }}>Refresh status</button>
      </div>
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

function MerchantSetup({ kitchenId, name, country, account, refresh }: {
  kitchenId: string; name?: string; country: 'AU' | 'NZ'; account?: string; refresh: () => void;
}) {
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState('');
  const url = 'https://api.fe3dr.com/api/webhooks/stripe?market=' + country + '&mode=live&merchant=1&kitchen=' + kitchenId;
  const currency = country === 'AU' ? 'AUD' : 'NZD';
  const fields = [
    ['account', 'Stripe account ID', 'acct_'],
    ['publishableKey', 'Live publishable key', 'pk_live_'],
    ['secretKey', 'Restricted live key', 'rk_live_'],
    ['webhookSecret', 'Webhook signing secret', 'whsec_'],
  ] as const;
  return <form className="space-y-4" autoComplete="off" onSubmit={async event => {
    event.preventDefault();
    if (saving) return;
    const form = event.currentTarget;
    const values = new FormData(form);
    form.reset();
    setSaving(true);
    setError('');
    try {
      await apiClient.put('/chef/stripe/merchant', {
        kitchenId, country, ...Object.fromEntries(fields.map(([field]) => [field, String(values.get(field) ?? '').trim()])),
      });
      refresh();
    } catch {
      setError('Could not connect. Check the kitchen owner, Stripe account, country and live keys. Refresh before trying again.');
    } finally {
      setSaving(false);
    }
  }}>
    <h3 className="font-semibold">Connect {name || 'your kitchen'} for {currency} payments</h3>
    <p>Use your own verified {country} Stripe account. Customers pay you directly. Stripe processing fees apply. Fe3dr takes no commission.</p>
    <ol className="list-decimal space-y-3 pl-5">
      <li>In <a className="text-herb underline" href="https://dashboard.stripe.com/apikeys" target="_blank" rel="noreferrer">Stripe API keys</a>, create a restricted live key. Allow read access to Accounts, Events and Payment Methods, and write access to Payment Intents and Charges and Refunds. Never enter a full secret key.</li>
      <li>In <a className="text-herb underline" href="https://dashboard.stripe.com/workbench/webhooks" target="_blank" rel="noreferrer">Stripe Webhooks</a>, add a live destination for Your account. Use this kitchen’s URL.
        <code className="my-2 block select-all break-all rounded-lg bg-bone p-3 text-xs">{url}</code>
        <details><summary className="cursor-pointer font-medium">Select these nine events</summary>
          <ul className="break-all">{['payment_intent.succeeded','payment_intent.payment_failed','charge.refunded','refund.created','refund.updated','refund.failed','charge.dispute.created','charge.dispute.updated','charge.dispute.closed'].map(kind => <li key={kind}>{kind}</li>)}</ul>
        </details>
      </li>
      <li>Enter the keys from that same account and destination. Fe3dr encrypts the keys for this kitchen.</li>
    </ol>
    {fields.map(([field, label, prefix]) => <label className="block font-medium" key={field}>{label}
      <input type={field === 'secretKey' || field === 'webhookSecret' ? 'password' : 'text'} name={field}
        autoComplete="off" required spellCheck={false} autoCapitalize="none" maxLength={512}
        readOnly={field === 'account' && !!account} defaultValue={field === 'account' ? account : undefined}
        placeholder={prefix + '…'} pattern={prefix + '[a-zA-Z0-9]+'} disabled={saving}
        className="mt-1 block w-full rounded-lg border border-mist bg-bone p-3" />
    </label>)}
    {error && <p role="alert">{error}</p>}
    <button className="rounded-lg bg-herb px-4 py-3 font-semibold text-white" type="submit" disabled={saving}>
      {saving ? 'Checking account…' : 'Verify and enable live ' + currency + ' payments'}
    </button>
  </form>;
}
