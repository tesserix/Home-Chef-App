import { customerRedirect, readSetupStatus } from './customer-route';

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

it.each([undefined, null, {}, { onboardingCompleted: 'false' }])(
  'keeps unknown setup state out of the form',
  async (body) => {
    await expect(
      readSetupStatus(
        async () => body,
        async () => {},
      ),
    ).rejects.toThrow();
  },
);

it('retries a transient outage without redirecting to setup', async () => {
  const read = jest
    .fn()
    .mockRejectedValueOnce(new Error('offline'))
    .mockResolvedValueOnce({ onboardingCompleted: true });
  await expect(readSetupStatus(read, async () => {})).resolves.toBe(true);
  expect(read).toHaveBeenCalledTimes(2);
});

it('accepts explicit incomplete and stops after a session change', async () => {
  await expect(readSetupStatus(async () => ({ onboardingCompleted: false }))).resolves.toBe(false);
  const read = jest.fn().mockRejectedValue({ response: { status: 401 } });
  await expect(readSetupStatus(read)).rejects.toBeDefined();
  expect(read).toHaveBeenCalledTimes(1);
});

it('cancels a pending retry after sign-out and bounds offline retries', async () => {
  let active = true;
  const read = jest.fn().mockRejectedValue(new Error('timeout'));
  await expect(
    readSetupStatus(
      read,
      async () => {
        active = false;
      },
      () => active,
    ),
  ).rejects.toThrow('Session changed');
  expect(read).toHaveBeenCalledTimes(1);
  read.mockClear();
  await expect(readSetupStatus(read, async () => {})).rejects.toThrow('timeout');
  expect(read).toHaveBeenCalledTimes(3);
});
