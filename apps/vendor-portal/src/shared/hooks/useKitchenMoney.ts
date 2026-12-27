import { createContext, useContext, useMemo } from 'react';

import { kitchenMoney } from '@/shared/utils/format';

export { kitchenMoney };

export const KitchenCurrency = createContext<string | undefined>(undefined);

export function useKitchenMoney(recordCurrency?: string) {
  const kitchenCurrency = useContext(KitchenCurrency);
  const currency = recordCurrency || kitchenCurrency;
  return useMemo(() => kitchenMoney(currency), [currency]);
}

export function useKitchenCurrency() {
  return useContext(KitchenCurrency);
}
