import { useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { apiClient } from '@/shared/services/api-client';
import type { Order } from '@/shared/types';

type Detail = {
  currency: string;
  stripeReceipt?:
    | { status: 'confirmed'; gross: number; fee: number; net: number }
    | { status: 'pending'; gross: number }
    | { status: 'unavailable' };
};

export function orderMoney(currency = 'INR') {
  return new Intl.NumberFormat('en-AU', { style: 'currency', currency, currencyDisplay: 'code' }).format;
}

export function StripeReceipt({ order }: { order: Order }) {
  const [open, setOpen] = useState(false);
  const query = useQuery({
    queryKey: ['stripe-receipt', order.chefId, order.id],
    queryFn: () => apiClient.get<Detail>(`/chef/orders/${order.id}`),
    enabled: open && !!order.hasStripeReceipt,
    refetchInterval: q => q.state.data?.stripeReceipt?.status === 'pending' && q.state.dataUpdateCount < 6 ? 10000 : false,
    retry: false,
  });
  if (!order.hasStripeReceipt) return null;
  const receipt = query.data?.stripeReceipt;
  const money = orderMoney(query.data?.currency ?? order.currency);
  return (
    <details onToggle={event => setOpen(event.currentTarget.open)} className="text-sm">
      <summary className="cursor-pointer font-medium">Stripe payment breakdown</summary>
      {open && (
        <div className="mt-2 space-y-1 tabular-nums" aria-live="polite">
          {query.isLoading ? 'Checking Stripe…' : query.isError || !receipt || receipt.status === 'unavailable' ? (
            <p>Fee details unavailable. Check the original charge in Stripe.</p>
          ) : (
            <>
              <p className="flex justify-between">Gross payment <span>{money(receipt.gross)}</span></p>
              {receipt.status === 'confirmed' ? (
                <>
                  <p className="flex justify-between">Stripe fee <span>{money(-receipt.fee)}</span></p>
                  <p className="flex justify-between font-semibold">Net after Stripe fee <span>{money(receipt.net)}</span></p>
                </>
              ) : <p>Stripe fee and net payment pending</p>}
              <p className="text-xs text-muted-foreground">Original payment before any refunds or disputes.</p>
            </>
          )}
          {receipt?.status !== 'confirmed' && !query.isFetching && (
            <button type="button" className="underline" onClick={() => void query.refetch()}>Refresh Stripe details</button>
          )}
        </div>
      )}
    </details>
  );
}
