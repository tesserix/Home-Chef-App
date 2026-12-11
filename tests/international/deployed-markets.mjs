import assert from 'node:assert/strict';

const origin = process.env.HOMECHEF_REGIONAL_TEST_ORIGIN || 'https://api.dev.fe3dr.com';
assert.equal(new URL(origin).hostname, 'api.dev.fe3dr.com', 'Smoke tests target development only');
let assertions = 0;
async function get(path, status = 200) {
  const response = await fetch(new URL(path, origin), { signal: AbortSignal.timeout(15000), redirect: 'error' });
  assert.equal(response.status, status, path);
  assertions++;
  return response.json();
}

assert.equal((await get('/health/ready')).ready, true);
const countries = await get('/api/v1/locations/countries');
const rows = Array.isArray(countries) ? countries : countries.data;
const { markets } = await get('/api/v1/markets');
for (const [country, currency, provider, rate, inclusive] of [
  ['IN', 'INR', 'cashfree', 5, false],
  ['AU', 'AUD', 'stripe', 10, true],
  ['NZ', 'NZD', 'stripe', 15, true],
]) {
  const { market } = await get(`/api/v1/markets/${country.toLowerCase()}`);
  assert.deepEqual(market, markets.find((m) => m.country_code === country));
  assert.equal(market.currency, currency);
  assert.equal(market.payment_provider, provider);
  assert.equal(market.status, country === 'IN' ? 'active' : 'planned');
  assert.ok(rows.some((row) => row.code === country), `${country} must be available in address selection`);
  const tax = await get(`/api/v1/tax-rates/lookup?country=${country}`);
  assert.equal(tax.country, country);
  assert.equal(tax.taxName, 'GST');
  assert.equal(tax.rate, rate);
  assert.equal(tax.inclusive, inclusive);
  assertions += 9;
  console.log(`${country}: country, ${currency}/${provider}, GST ${rate}% and launch state verified`);
}
assert.equal((await get('/api/v1/markets/US', 404)).code, 'unsupported_market');
assert.equal((await get('/api/v1/locations/autocomplete?q=Queen&country=US', 400)).code, 'unsupported_market');
await get('/bff/api/v1/addresses', 401);
console.log(`${assertions} deployed development assertions passed; no records or payments created`);
