import { customerRedirect } from './customer-route';

const firstLogin = { authenticated: true, completed: false, checked: false };
const needsDetails = { ...firstLogin, checked: true };
const complete = { ...firstLogin, completed: true };

it('waits for the current session and enters setup once, preserving later steps', () => {
  expect(customerRedirect(['(auth)', 'login'], firstLogin)).toBeNull();
  expect(customerRedirect(['(tabs)'], firstLogin)).toBeNull();
  expect(customerRedirect(['(auth)', 'login'], needsDetails)).toBe('/(onboarding)/user-info');
  for (const step of ['user-info', 'address', 'preferences']) {
    expect(customerRedirect(['(onboarding)', step], needsDetails)).toBeNull();
  }
  expect(customerRedirect(['(onboarding)', 'preferences'], complete)).toBe('/(tabs)');
  expect(customerRedirect(['(tabs)'], complete)).toBeNull();
});

it('does not interrupt returning customers, guest browsing or paused accounts', () => {
  expect(customerRedirect(['(auth)', 'login'], complete)).toBe('/(tabs)');
  expect(customerRedirect(['cart'], complete)).toBeNull();
  expect(customerRedirect(['account-paused'], needsDetails)).toBeNull();
  const guest = { ...firstLogin, authenticated: false };
  expect(customerRedirect(['(auth)', 'login'], guest)).toBeNull();
  expect(customerRedirect(['chef', 'id'], guest)).toBeNull();
  expect(customerRedirect(['(onboarding)', 'user-info'], guest)).toBe('/(tabs)');
});
