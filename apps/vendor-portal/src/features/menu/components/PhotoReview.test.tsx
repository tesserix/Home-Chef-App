// @vitest-environment jsdom
import { act } from 'react';
import { createRoot } from 'react-dom/client';
import { it, expect, vi } from 'vitest';
import { PhotoReview } from './PhotoReview';
import { apiClient } from '@/shared/services/api-client';

vi.mock('@/shared/services/api-client', () => ({ apiClient: { postForm: vi.fn() } }));

it.each(['original', 'adjusted', 'offline'])('keeps review explicit for %s', async (choice) => {
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true);
  URL.createObjectURL = vi.fn(() => 'blob:dish');
  URL.revokeObjectURL = vi.fn();
  const file = new File(['dish'], 'original.jpg', { type: 'image/jpeg' });
  const finish = vi.fn();
  const draft = {
    name: 'Chicken curry',
    description: 'Golden curry in a bowl.',
    fix: 'brighten',
    jpeg: btoa('brighter'),
  };
  const post = vi.mocked(apiClient.postForm);
  post.mockClear();
  if (choice === 'offline') post.mockRejectedValueOnce(new Error('offline'));
  else post.mockResolvedValueOnce(draft);
  const root = createRoot(document.createElement('div'));
  try {
    await act(async () =>
      root.render(<PhotoReview file={file} remaining={1} canFill finish={finish} />),
    );
    await act(async () => {
      await vi.waitFor(() => expect(post).toHaveBeenCalledTimes(1));
    });
    expect(finish).not.toHaveBeenCalled();
    const adjusted = choice === 'adjusted';
    if (adjusted)
      await act(async () =>
        document.querySelector<HTMLInputElement>('input[type=checkbox]')!.click(),
      );
    const button = Array.from(document.querySelectorAll('button')).find(
      (b) => b.textContent === (adjusted ? 'Use adjusted photo' : 'Keep original'),
    );
    expect(button).toBeDefined();
    await act(async () => button!.click());
    expect(finish).toHaveBeenCalledTimes(1);
    expect(finish.mock.calls[0]?.[0].name).toBe(adjusted ? 'dish.jpg' : 'original.jpg');
    expect(finish.mock.calls[0]?.[1]).toEqual(adjusted ? draft : undefined);
  } finally {
    await act(async () => root.unmount());
    vi.unstubAllGlobals();
  }
});
