import type PostHog from 'posthog-react-native';

const OPT_OUT_KEY = 'fe3dr.analytics-opt-out';
const USER_KEY = 'fe3dr.analytics-user';

export interface AnalyticsStorage {
  getItem(key: string): Promise<string | null>;
  setItem(key: string, value: string): Promise<void>;
  removeItem(key: string): Promise<void>;
}

export interface AnalyticsOptions {
  PostHog: typeof PostHog;
  storage: AnalyticsStorage;
  key: string | undefined;
  environment: string | undefined;
  app: 'customer' | 'vendor' | 'admin';
  platform: string;
  version: string;
}

export type Analytics = ReturnType<typeof createAnalytics>;

export function createAnalytics({ PostHog: Client, storage, key, environment, app, platform, version }: AnalyticsOptions) {
  const tags = { environment: environment || 'development', app, platform, app_version: version };
  let client: PostHog | null = null;
  let userId: string | null = null;
  let off = false;

  const start = () => {
    if (client || off || !key) return;
    client = new Client(key, {
      host: 'https://eu.i.posthog.com',
      persistence: 'file',
      customStorage: storage,
      captureAppLifecycleEvents: true,
      enableSessionReplay: false,
      disableSurveys: true,
      preloadFeatureFlags: false,
      personProfiles: 'identified_only',
      before_send: (event) => {
        if (!event || off) return null;
        // Launch links can carry sign-in codes, so no URL property is ever sent.
        const { url, $current_url, $referrer, $referring_domain, ...properties } = event.properties ?? {};
        return { ...event, properties: { ...properties, ...tags } };
      },
    });
  };

  // Analytics must never break the app.
  let queue: Promise<unknown> = storage
    .getItem(OPT_OUT_KEY)
    .catch(() => null)
    .then((flag) => {
      off = flag === '1';
      start();
    });
  const run = (action: () => unknown) => (queue = queue.then(action).catch(() => undefined));

  return {
    /** `undefined` means the session is still loading. */
    identify: (id: string | null | undefined) =>
      run(async () => {
        if (id === undefined) return;
        userId = id;
        const previous = await storage.getItem(USER_KEY);
        if (previous && previous !== id) client?.reset();
        if (!id) return storage.removeItem(USER_KEY);
        await storage.setItem(USER_KEY, id);
        if (!off) client?.identify(id);
      }),
    screen: (name: string) => run(() => void (!off && client?.screen(name))),
    capture: (event: string, properties?: Record<string, string | number | boolean>) =>
      run(() => void (!off && client?.capture(event, properties))),
    isEnabled: () => queue.then(() => !off),
    setEnabled: async (enabled: boolean) => {
      await queue;
      off = !enabled;
      if (off) {
        await storage.setItem(OPT_OUT_KEY, '1');
        client?.optOut();
        return;
      }
      await storage.removeItem(OPT_OUT_KEY);
      start();
      client?.optIn();
      if (userId) client?.identify(userId);
    },
  };
}
