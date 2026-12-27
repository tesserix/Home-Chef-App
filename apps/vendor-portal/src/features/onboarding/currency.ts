import { useQuery } from '@tanstack/react-query';
import { apiClient } from '@/shared/services/api-client';

interface Country {
  code: string;
  name: string;
  nativeName?: string;
  callingCode: string;
  currencyCode?: string;
  flagEmoji?: string;
  region?: string;
}

export function useCountries() {
  const { data } = useQuery({
    queryKey: ['locations', 'countries'],
    queryFn: () => apiClient.get<{ data: Country[] }>('/locations/countries'),
    staleTime: 30 * 60_000,
  });
  return data?.data ?? [];
}

export function useOnboardingCurrency(country: string) {
  return useCountries().find(row => row.code === country)?.currencyCode;
}
