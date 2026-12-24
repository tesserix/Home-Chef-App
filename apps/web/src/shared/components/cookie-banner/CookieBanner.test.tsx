import { act, cleanup, render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter } from 'react-router';
import { afterEach, describe, expect, it } from 'vitest';
import { CookieBanner, openCookiePreferences } from './CookieBanner';

afterEach(() => {
  cleanup();
  localStorage.clear();
});

describe('CookieBanner', () => {
  it('reopens with the saved choices so analytics can be withdrawn', async () => {
    localStorage.setItem('cookie-consent-v2', JSON.stringify({ analytics: true }));
    render(<MemoryRouter><CookieBanner /></MemoryRouter>);
    expect(screen.queryByRole('dialog')).toBeNull();

    act(() => openCookiePreferences());
    const box = screen.getByRole('checkbox', { name: 'Analytics' }) as HTMLInputElement;
    expect(box.checked).toBe(true);
    await userEvent.click(box);
    await userEvent.click(screen.getByRole('button', { name: 'Save preferences' }));

    expect(JSON.parse(localStorage.getItem('cookie-consent-v2')!).analytics).toBe(false);
  });
});
