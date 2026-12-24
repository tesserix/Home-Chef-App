export const addressCurrencies = { AU: 'AUD', NZ: 'NZD', IN: 'INR' };

export function isMarket(code?: string): code is keyof typeof addressCurrencies {
  return code === 'AU' || code === 'NZ' || code === 'IN';
}

export function addressMarket(saved?: string) {
  if (isMarket(saved)) return saved;
  const { timeZone, locale } = Intl.DateTimeFormat().resolvedOptions();
  if (timeZone.startsWith('Australia/')) return 'AU';
  if (['Pacific/Auckland', 'Pacific/Chatham'].includes(timeZone)) return 'NZ';
  if (['Asia/Kolkata', 'Asia/Calcutta'].includes(timeZone)) return 'IN';
  const region = new Intl.Locale(locale).region;
  return isMarket(region) ? region : 'IN';
}
