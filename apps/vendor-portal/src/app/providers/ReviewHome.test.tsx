// @vitest-environment jsdom
import { act } from 'react';
import { createRoot } from 'react-dom/client';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { expect, it, vi } from 'vitest';
import { ReviewHome } from './ReviewHome';

vi.mock('@/shared/components/KitchenTeam', () => ({ KitchenTeam: () => null }));
vi.mock('@/shared/services/api-client', () => ({ apiClient: { get: () => new Promise(() => {}) } }));

it('lets an Australian applicant open the country checklist and correct a saved profile', async () => {
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true);
  const qc = new QueryClient();
  qc.setQueryData(['vendor-review'], {
    status: 'pending_review', chefId: 'one', country: 'AU', docsComplete: false,
    requiredDocsMissing: ['food_safety_cert'],
    profile: { businessName: 'Sun Kitchen', description: 'Family recipes' },
  });
  qc.setQueryData(['chef', 'documents'], []);
  const el = document.createElement('div');
  const root = createRoot(el);
  const click = async (text: string) => {
    const button = Array.from(el.querySelectorAll('button')).find(b => b.textContent === text);
    expect(button).toBeTruthy();
    await act(async () => button!.click());
  };
  try {
    await act(async () => root.render(
      <QueryClientProvider client={qc}>
        <ReviewHome logout={async () => {}} />
      </QueryClientProvider>,
    ));
    expect(el.textContent).toContain('Sun Kitchen');
    await click('Manage documents');
    expect(el.textContent).toContain('Food business registration');
    expect(el.textContent).not.toContain('FSSAI');
    await click('Edit kitchen profile');
    expect(el.querySelector<HTMLInputElement>('input[name="businessName"]')?.value).toBe('Sun Kitchen');
  } finally {
    await act(async () => root.unmount());
    qc.clear();
    vi.unstubAllGlobals();
  }
});
