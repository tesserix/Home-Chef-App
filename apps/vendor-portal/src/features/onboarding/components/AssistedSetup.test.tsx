// @vitest-environment jsdom
import { act } from 'react';
import { createRoot } from 'react-dom/client';
import { expect, it, vi } from 'vitest';
import { apiClient } from '@/shared/services/api-client';
import { AssistedSetup } from './AssistedSetup';

vi.mock('@/shared/services/api-client', () => ({ apiClient: { get: vi.fn(), post: vi.fn() } }));
vi.mock('../currency', () => ({ useOnboardingCurrency: () => 'AUD' }));
vi.mock('@/app/store/onboarding-store', () => ({ useOnboardingStore: () => 'AU' }));

it('asks before delegating, binds the reviewed revision and revokes only its grant', async () => {
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true);
  const draft = {
    id: 'docket-one', revision: 5, state: 'ready',
    plan: {
      currency: 'AUD', kitchen: 'Sam', open: '', close: '', weekdays: [], step: 2,
      notes: '', description: 'Our kitchen', items: [{
        name: 'Lemon rice', price: 8, size: 'Bowl', serves: 1, days: [], dates: [],
        photos: [], description: 'A bowl of rice with fresh lemon.', submitted: false,
      }],
    },
  };
  vi.mocked(apiClient.get).mockResolvedValueOnce(draft);
  vi.mocked(apiClient.post)
    .mockResolvedValueOnce({ ...draft, state: 'delegated', revision: 6, grantId: 'permission-one', expiresAt: '2027-03-15T00:00:00Z' })
    .mockResolvedValueOnce({ ...draft, state: 'finished', revision: 7 });
  const host = document.createElement('div');
  document.body.appendChild(host);
  const root = createRoot(host);
  const click = async (label: string) => {
    const target = Array.from(host.querySelectorAll('button')).find(b => b.textContent?.includes(label));
    expect(target).toBeTruthy();
    await act(async () => target!.click());
  };
  try {
    await act(async () => root.render(<AssistedSetup pending />));
    await click('Review setup drafts');
    await click('Review permissions');
    expect(host.textContent).toContain('Lemon rice · AUD 8.00');
    expect(host.textContent).toContain('Photos become public');
    expect(apiClient.post).not.toHaveBeenCalled();
    await click('Lock menu and authorise for 7 days');
    expect(apiClient.post).toHaveBeenCalledWith('/chef/onboarding/docket', {
      action: 'finishAndDelegate', id: draft.id, revision: 5,
    });
    await click('Revoke permission');
    expect(apiClient.post).toHaveBeenLastCalledWith('/chef/onboarding/docket', {
      action: 'revoke', id: draft.id, revision: 6, grantId: 'permission-one',
    });
    expect(host.textContent).not.toContain('Automatic submission is on');
  } finally {
    await act(async () => root.unmount());
    host.remove();
    vi.unstubAllGlobals();
  }
});
