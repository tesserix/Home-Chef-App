import { useQuery } from '@tanstack/react-query';
import { useAuthStore } from '../store/auth-store';
import { useKitchen } from '../store/kitchen';
import { api } from '../lib/api';
import { formatMoney } from '../lib/format';
import { getMarket, type Market } from '../lib/market';

function useKitchenMarketQuery(enabled = true) {
  const owner = useAuthStore((s) => s.user?.id);
  const kitchen = useKitchen((s) => s.selected?.id);
  return useQuery({
    enabled,
    queryKey: ['chef', 'market', owner, kitchen ?? 'own'],
    queryFn: () =>
      api.get<{ country?: string; currency?: string }>('/chef/profile').then((r) => r.data),
    staleTime: 5 * 60_000,
  });
}

// The submitted kitchen's market, from its registered country. Undefined while
// loading so callers don't flash India-only UI at an AU/NZ chef.
export function useKitchenMarket(): Market | undefined {
  const { data } = useKitchenMarketQuery();
  return data ? getMarket(data.country) : undefined;
}

// For screens whose checklist depends on the market and must not read a failed
// lookup as "nothing required".
export function useKitchenMarketState(enabled = true): {
  market: Market | undefined;
  isError: boolean;
  refetch: () => void;
} {
  const { data, isError, refetch } = useKitchenMarketQuery(enabled);
  return { market: data ? getMarket(data.country) : undefined, isError, refetch: () => void refetch() };
}

// Formats an amount in the kitchen's own currency.
export function useKitchenMoney(): (amount: number | null | undefined) => string {
  const currency = useKitchenMarketQuery().data?.currency;
  return (amount) => currency ? formatMoney(amount, currency) : '—';
}
