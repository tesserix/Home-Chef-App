export function kitchenMoney(currency?: string) {
  const code = currency?.trim().toUpperCase();
  if (!code || !/^[A-Z]{3}$/.test(code)) return () => '—';
  const locale = code === 'INR' ? 'en-IN' : code === 'NZD' ? 'en-NZ' : 'en-AU';
  return new Intl.NumberFormat(locale, {
    style: 'currency', currency: code, currencyDisplay: 'code',
  }).format;
}
