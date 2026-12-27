import { renderToStaticMarkup } from 'react-dom/server';
import { expect, it } from 'vitest';
import { KitchenCurrency, useKitchenMoney } from './useKitchenMoney';

function Price({ currency }: { currency?: string }) {
  const money = useKitchenMoney(currency);
  return <span>{money(123456.78)}</span>;
}

it('uses the active kitchen unless a transaction specifies its own currency', () => {
  const html = renderToStaticMarkup(
    <KitchenCurrency.Provider value="AUD">
      <Price />
      <Price currency="NZD" />
      <Price currency="INR" />
    </KitchenCurrency.Provider>,
  ).replace(/\s/g, ' ');
  expect(html).toContain('AUD 123,456.78');
  expect(html).toContain('NZD 123,456.78');
  expect(html).toContain('INR 1,23,456.78');
});

it('does not assume INR while the kitchen is loading', () => {
  expect(renderToStaticMarkup(<Price />)).toBe('<span>—</span>');
});
