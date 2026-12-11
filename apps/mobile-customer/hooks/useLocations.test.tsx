import { jest, it, expect } from '@jest/globals';
jest.mock('react-native-css-interop/jsx-runtime', () => require('react/jsx-runtime'));
jest.mock('react-native-css-interop/jsx-dev-runtime', () => require('react/jsx-dev-runtime'));
import React from 'react';
import { act, create } from 'react-test-renderer';
import { useQuery } from '@tanstack/react-query';
import { api } from '../lib/api';
import { useAddressAutocomplete } from './useLocations';

jest.mock('../lib/api', () => ({ api: { get: jest.fn() } }));
jest.mock('@tanstack/react-query', () => ({ useQuery: jest.fn(() => ({})) }));

(globalThis as typeof globalThis & { IS_REACT_ACT_ENVIRONMENT: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

it.each(['IN', 'AU', 'NZ'])('requests and caches address suggestions for %s', async (country) => {
  jest.mocked(api.get).mockResolvedValue({ data: { data: [] } });
  function Search() { useAddressAutocomplete('Queen Street', country); return null; }
  let screen: ReturnType<typeof create>;
  await act(async () => { screen = create(<Search />); });
  const options = jest.mocked(useQuery).mock.calls.at(-1)![0];
  expect(options.queryKey).toContain(country);
  await (options.queryFn as () => Promise<unknown>)();
  expect(api.get).toHaveBeenCalledWith(`/v1/locations/autocomplete?q=Queen%20Street&country=${country}`);
  await act(async () => screen.unmount());
});
