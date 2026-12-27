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

it.each([Login, Register])('%p leaves push setup and routing to the signed-in layout', async screen => {
  jest.clearAllMocks();
  await screen().props.onHostedSignIn('Google');
  expect(mockSetSession).toHaveBeenCalledTimes(1);
  expect(mockRegisterPush).not.toHaveBeenCalled();
  expect(mockReplace).not.toHaveBeenCalled();
});
