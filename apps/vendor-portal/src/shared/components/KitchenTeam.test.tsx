// @vitest-environment jsdom
import { act } from 'react';
import { createRoot } from 'react-dom/client';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { it, expect, vi } from 'vitest';
import { KitchenTeam } from './KitchenTeam';
import { apiClient } from '../services/api-client';

vi.mock('../services/api-client', () => ({ apiClient: { get: vi.fn(), post: vi.fn() } }));

it('keeps invitations owner-only and offers a separate personal kitchen to a chef', async () => {
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true);
  const host = document.body.appendChild(document.createElement('div'));
  const root = createRoot(host);
  const query = new QueryClient({defaultOptions:{queries:{retry:false}}});
  const kitchen = {id:'olive', name:'Olive', role:'chef', primary:false, verified:false};
  sessionStorage.setItem('vendor.kitchen.undefined', JSON.stringify(kitchen));
  vi.mocked(apiClient.get).mockResolvedValue({kitchens:[kitchen], members:[], invites:[]});
  try {
    await act(async () => root.render(<QueryClientProvider client={query}><KitchenTeam /></QueryClientProvider>));
    host.querySelector('dialog')!.showModal = vi.fn();
    await act(async () => host.querySelector('button')!.click());
    await vi.waitFor(() => expect(host.textContent).toContain('Create my own kitchen'));
    expect(host.textContent).not.toContain('Send invitation');
    expect(host.textContent).toContain('Leave kitchen');
    expect(host.textContent).toContain('Join kitchen');
    vi.mocked(apiClient.get).mockResolvedValue({kitchens:[{...kitchen,role:'owner'}], members:[], invites:[]});
    await act(async () => { await query.invalidateQueries(); });
    await vi.waitFor(() => expect(host.textContent).toContain('Send invitation'));
    expect(host.querySelector('select')?.value).toBe('chef');
    expect(host.textContent).toContain('including payouts');
  } finally {
    await act(async () => root.unmount());
    query.clear();
    host.remove();
    sessionStorage.clear();
    vi.unstubAllGlobals();
  }
});
