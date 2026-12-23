jest.mock("react-native-css-interop/jsx-runtime", () => require("react/jsx-runtime"));
jest.mock("react-native-css-interop/jsx-dev-runtime", () => require("react/jsx-dev-runtime"));
import Login from '../app/(auth)/login';
import Register from '../app/(auth)/register';

const mockReplace = jest.fn();
const mockSetSession = jest.fn();
const mockRegisterPush = jest.fn();
jest.mock('expo-router', () => ({
  router: { replace: (...args: unknown[]) => mockReplace(...args) },
  useLocalSearchParams: () => ({}),
}));
jest.mock('@homechef/mobile-shared/screens', () => ({ LoginScreen: () => null }));
jest.mock('@homechef/mobile-shared/theme', () => ({
  customerColors: { coral: { DEFAULT: 'red', pressed: 'red' } },
}));
jest.mock('@homechef/mobile-shared/auth', () => ({
  useAuth: () => ({ completeSignIn: jest.fn() }),
  signInWithCognito: async () => ({ idToken: 'test' }),
  autoLogin: async () => ({ session_token: 'session', user: { id: 'new', role: 'customer' } }),
}));
jest.mock('@homechef/mobile-shared/hooks', () => ({
  getRawFCMToken: async () => 'device',
  registerDeviceToken: () => mockRegisterPush(),
}));
jest.mock('../store/auth-store', () => ({
  useAuthStore: Object.assign(() => ({ setAuthResponse: mockSetSession }), {
    getState: () => ({ onboardingComplete: false }),
  }),
}));
jest.mock('./api', () => ({ api: {} }));

it.each([Login, Register])('%p never replaces a route after late push registration', async screen => {
  jest.clearAllMocks();
  let finish!: () => void;
  const pending = new Promise<void>(resolve => { finish = resolve; });
  mockRegisterPush.mockReturnValueOnce(pending);
  const signIn = screen().props.onHostedSignIn('Google');
  await new Promise<void>(resolve => setImmediate(resolve));
  expect(mockSetSession).toHaveBeenCalledTimes(1);
  expect(mockRegisterPush).toHaveBeenCalledTimes(1);
  // The root may already have opened the details form or a later wizard step.
  finish();
  await signIn;
  expect(mockReplace).not.toHaveBeenCalled();
});
