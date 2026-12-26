import { useQuery } from '@tanstack/react-query';
import { apiClient } from '@/shared/services/api-client';
import type { Chef } from '@/shared/types';

// Older saved carts did not retain the kitchen currency. Resolve it before
// showing prices or choosing a checkout country for those carts.
export function useCartMarket(chefId: string | null, chef: Pick<Chef, 'currency' | 'testMode'> | null) {
  const legacy = Boolean(chefId && !chef?.currency);
  const { data, isError } = useQuery({
    queryKey: ['chef', chefId],
    queryFn: () => apiClient.get<Chef>(`/chefs/${chefId}`),
    enabled: legacy,
  });
  const kitchen = legacy ? data : chef;
  return {
    currency: kitchen?.currency?.toUpperCase(),
    testMode: kitchen?.testMode,
    error: legacy && (isError || Boolean(data && !data.currency)),
  };
}
