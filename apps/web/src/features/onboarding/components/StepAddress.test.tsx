import { render, screen, waitFor, cleanup, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { apiClient } from '@/shared/services/api-client';
import { useOnboardingStore } from '@/app/store/onboarding-store';
import { StepAddress } from './StepAddress';

afterEach(cleanup);
beforeEach(() => {
  useOnboardingStore.getState().reset();
  vi.restoreAllMocks();
});

it.each([
  ['AU', 'Australia', 'VIC', 'Victoria', 'Melbourne', '3000'],
  ['NZ', 'New Zealand', 'AUK', 'Auckland', 'Auckland', '1010'],
])('keeps %s onboarding region, city and four-digit postcode', async (country, name, state, stateName, city, postcode) => {
  const get = vi.spyOn(apiClient, 'get').mockImplementation(async (path) => {
    if (path === '/locations/countries') return [{ code: 'IN', name: 'India' }, { code: country, name }];
    if (path === `/locations/countries/${country}/states`) return [{ code: state, name: stateName }];
    if (path === `/locations/states/${state}/cities?country=${country}`) return [{ name: city }];
    return [];
  });
  const user = userEvent.setup();
  render(<StepAddress />);
  await screen.findByRole('option', { name });
  await user.selectOptions(screen.getByLabelText('Country'), country);
  await screen.findByRole('option', { name: stateName });
  await user.selectOptions(screen.getByLabelText('State'), state);
  await within(screen.getByLabelText('City')).findByRole('option', { name: city });
  await user.selectOptions(screen.getByLabelText('City'), city);
  await user.type(screen.getByLabelText('Postcode'), postcode);
  await waitFor(() => expect(get).toHaveBeenCalledWith(`/locations/states/${state}/cities?country=${country}`));
  expect(useOnboardingStore.getState().data).toMatchObject({
    addressCountry: country, addressState: state, addressCity: city, addressPostalCode: postcode,
  });
});

it('offers Office and starts without a preselected address label', async()=>{
 vi.spyOn(apiClient,'get').mockResolvedValue([]);
 render(<StepAddress/>);
 expect(useOnboardingStore.getState().data.addressLabel).toBe('');
 await userEvent.click(screen.getByRole('radio',{name:'Office'}));
 expect(useOnboardingStore.getState().data.addressLabel).toBe('Office');
});
