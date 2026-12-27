import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { renderToStaticMarkup } from 'react-dom/server';
import { expect, it } from 'vitest';
import RewardsPage from './RewardsPage';

it.each(['AUD', 'NZD', 'INR'])('shows kitchen currency across rewards in %s', currency => {
  const client = new QueryClient({ defaultOptions: { queries: { gcTime: Infinity } } });
  client.setQueryData(['chef', 'rewards'], {
    referral: {
      enabled: true, currency, referrerAmount: 500, refereeAmount: 250, milestoneOrders: 10,
      code: 'TEST', link: '/join', totalEarned: 35,
      referrals: [{ kitchenName: 'Kitchen', status: 'rewarded', createdAt: '2026-01-01', reward: 15 }],
    },
    loyalty: {
      enabled: true, points: 11.36, lifetimePoints: 11.36, earnRate: 1, minConvertPoints: 10000,
      canConvert: false, convertValue: 0.06,
    },
    pendingPayoutCredit: 12.75,
  });
  const html = renderToStaticMarkup(
    <QueryClientProvider client={client}><RewardsPage /></QueryClientProvider>,
  ).replace(/\s/g, ' ');
  for (const amount of ['0.06', '1.00', '500.00', '250.00', '35.00', '15.00', '12.75']) {
    expect(html).toContain(`${currency} ${amount}`);
  }
  if (currency !== 'INR') expect(html).not.toMatch(/₹|INR/);
  client.clear();
});

it('keeps the balance visible without advertising unconfigured rewards', () => {
  const client = new QueryClient({ defaultOptions: { queries: { gcTime: Infinity } } });
  client.setQueryData(['chef', 'rewards'], {
    referral: { enabled: false, currency: 'NZD', referrals: [] },
    loyalty: { enabled: false, points: 12.75, minConvertPoints: 0 },
  });
  const html = renderToStaticMarkup(
    <QueryClientProvider client={client}><RewardsPage /></QueryClientProvider>,
  );
  expect(html).toContain('12.75');
  expect(html).not.toMatch(/Copy|cashback|share your code|NaN|Infinity/);
  client.clear();
});
