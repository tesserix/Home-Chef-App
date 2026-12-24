// @vitest-environment jsdom
import { act } from 'react';
import { createRoot } from 'react-dom/client';
import { it, expect, vi } from 'vitest';
import { StepKitchenDetails } from './StepKitchenDetails';
import { apiClient } from '@/shared/services/api-client';
import { useOnboardingStore } from '@/app/store/onboarding-store';

vi.mock('@/shared/services/api-client', () => ({ apiClient: { post: vi.fn() } }));

it('guides an empty tap, drafts with a cuisine and waits for approval', async () => {
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true);
  const host = document.body.appendChild(document.createElement('div'));
  const root = createRoot(host);
  const post = vi.mocked(apiClient.post);
  const text = 'I cook South Indian meals in my home kitchen for you to enjoy.';
  post.mockResolvedValueOnce({ description: text, tags: ['Dosa'] });
  const button = (label: string) =>
    Array.from(host.querySelectorAll('button')).find((b) => b.textContent?.trim() === label)!;
  try {
    useOnboardingStore.getState().reset();
    await act(async () => root.render(<StepKitchenDetails errors={{}} />));
    await act(async () => button('Draft with AI').click());
    expect(post).not.toHaveBeenCalled();
    expect(document.activeElement).toBe(button('South Indian'));
    await act(async () => button('South Indian').click());
    await act(async () => button('Draft with AI').click());
    expect(post).toHaveBeenCalledTimes(1);
    expect(host.textContent).toContain(text);
    expect(useOnboardingStore.getState().data.description).toBeFalsy();
    await act(async () => button('Use draft').click());
    expect(useOnboardingStore.getState().data.description).toBe(text);
  } finally {
    await act(async () => root.unmount());
    host.remove();
    useOnboardingStore.getState().reset();
    vi.unstubAllGlobals();
  }
});
