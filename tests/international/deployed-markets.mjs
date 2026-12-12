import assert from 'node:assert/strict';

const origin = process.env.HOMECHEF_REGIONAL_TEST_ORIGIN || 'https://api.dev.fe3dr.com';
assert.equal(new URL(origin).hostname, 'api.dev.fe3dr.com', 'Smoke tests target development only');
let assertions = 0;
async function get(path, status = 200, method = 'GET') {
  const response = await fetch(new URL(path, origin), { signal: AbortSignal.timeout(15000), redirect: 'error', method });
  assert.equal(response.status, status, path);
  assertions++;
  return response.json();
}

assert.equal((await get('/health/ready')).ready, true);
assertions++;
const countries = await get('/api/v1/locations/countries');
const rows = Array.isArray(countries) ? countries : countries.data;
const currencies = await get("/api/v1/currencies");
const { markets } = await get('/api/v1/markets');
for (const [country, currency, provider, rate, inclusive] of [
  ['IN', 'INR', 'cashfree', 5, false],
  ['AU', 'AUD', 'stripe', 10, true],
  ['NZ', 'NZD', 'stripe', 15, true],
]) {
  const { market } = await get(`/api/v1/markets/${country.toLowerCase()}`);
  assert.deepEqual(market, markets.find((m) => m.country_code === country));
  assert.equal(market.currency, currency);
  assert.ok(currencies.some((row) => row.code === currency && row.isActive && row.decimalPlaces === 2));
  assert.equal(market.payment_provider, provider);
  assert.equal(market.status, country === 'IN' ? 'active' : 'planned');
  assert.ok(rows.some((row) => row.code === country), `${country} must be available in address selection`);
  const regions = (await get(`/api/v1/locations/countries/${country}/states`)).data;
  assert.equal(regions.length, country === 'IN' ? 36 : country === 'AU' ? 8 : 17);
  if (country !== 'IN') {
    for (const region of regions) {
      const cities = (await get(`/api/v1/locations/states/${region.code}/cities?country=${country}`)).data;
      assert.ok(cities.length > 0, `${region.id} has selectable cities`);
      assert.ok(cities.every((city) => city.stateId === region.id));
      assertions += 2;
    }
  }
  const tax = await get(`/api/v1/tax-rates/lookup?country=${country}`);
  assert.equal(tax.country, country);
  assert.equal(tax.taxName, 'GST');
  assert.equal(tax.rate, rate);
  assert.equal(tax.inclusive, inclusive);
  assertions += 11;
  console.log(`${country}: country, ${currency}/${provider}, GST ${rate}% and launch state verified`);
}
assert.equal((await get('/api/v1/markets/US', 404)).code, 'unsupported_market');
assertions++;
assert.equal((await get('/api/v1/locations/autocomplete?q=Queen&country=US', 400)).code, 'unsupported_market');
assertions++;
await get('/bff/api/v1/addresses', 401);
for (const path of ['/api/v1/driver/onboarding/status', '/api/v1/delivery/earnings', '/api/v1/delivery/stripe/status']) await get(path, 401);
for (const path of ['/api/v1/driver/onboarding/personal', '/api/v1/driver/onboarding/payout', '/api/v1/delivery/stripe/connect']) await get(path, 401, 'POST');
for (const market of ['AU', 'NZ']) {
  for (const mode of ['test', 'live']) {
    for (const path of ['/webhooks/stripe', '/api/webhooks/stripe']) {
      const rejected = await get(`${path}?market=${market}&mode=${mode}`, 401, 'POST');
      assert.equal(rejected.error, 'Invalid signature', `${market}/${mode} must reach the Stripe signature guard`);
      assertions++;
    }
  }
}
console.log(`${assertions} deployed development assertions passed; no records or payments created`);
