// @vitest-environment jsdom
import { act } from 'react';
import { createRoot } from 'react-dom/client';
import { MemoryRouter, Route, Routes } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { afterEach, expect, it, vi } from 'vitest';
import { apiClient } from '@/shared/services/api-client';
import MenuItemFormPage from './MenuItemFormPage';

vi.mock('@/shared/services/api-client', () => ({ apiClient: { get: vi.fn() } }));

const item = {
  id: 'dish', name: 'Paneer curry', description: 'Paneer in tomato gravy',
  price: 280, prepTime: 25, portionSize: '250 g', serves: 2,
  dietaryTags: ['vegetarian'], allergens: ['milk'], images: [],
};

const host = document.createElement('div');
let root: ReturnType<typeof createRoot>;
let client: QueryClient;

async function openEditor(load: () => Promise<typeof item>) {
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true);
  vi.stubGlobal('ResizeObserver', class { observe() {} unobserve() {} disconnect() {} });
  vi.mocked(apiClient.get).mockImplementation(async (path) => {
    if (path === '/chef/menu/items/dish') return load();
    if (path === '/chef/menu/categories') return [];
    if (path === '/chef/menu') return { items: [] };
    if (path === '/chef/profile') return { country: 'IN', currency: 'INR' };
    return { priceGuide: 500, photoReview: true };
  });
  client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  document.body.append(host);
  root = createRoot(host);
  await act(async () => {
    root.render(
      <QueryClientProvider client={client}>
        <MemoryRouter initialEntries={['/menu/dish/edit']}>
          <Routes>
            <Route path="/menu" element={<p>Menu list</p>} />
            <Route path="/menu/:id/edit" element={<MenuItemFormPage />} />
          </Routes>
        </MemoryRouter>
      </QueryClientProvider>,
    );
  });
}

afterEach(async () => {
  await act(async () => root.unmount());
  host.remove();
  client.clear();
  vi.unstubAllGlobals();
});

async function flushQueries() {
  await act(async () => { await new Promise(resolve => setTimeout(resolve, 0)); });
}

it('populates a direct edit link once and preserves edits on background refresh', async () => {
  let resolve!: (value: typeof item) => void;
  const response = new Promise<typeof item>(done => { resolve = done; });
  await openEditor(() => response);
  expect(host.querySelector('form')).toBeNull();
  resolve(item);
  await vi.waitFor(async () => {
    await flushQueries();
    expect(host.querySelector<HTMLInputElement>('[name=name]')?.value).toBe(item.name);
  });
  expect(host.querySelector<HTMLInputElement>('[name=price]')?.value).toBe('280');
  expect(host.querySelector<HTMLTextAreaElement>('[name=description]')?.value).toBe(item.description);
  const name = host.querySelector<HTMLInputElement>('[name=name]')!;
  await act(async () => {
    Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')!.set!.call(name, 'My curry');
    name.dispatchEvent(new Event('input', { bubbles: true }));
  });
  client.setQueryData(['chef-menu-item', item.id], { ...item, name: 'Server update' });
  await flushQueries();
  expect(name.value).toBe('My curry');
});

it('offers retry instead of a blank editor when the dish cannot load', async () => {
  await openEditor(async () => { throw new Error('offline'); });
  await vi.waitFor(async () => {
    await flushQueries();
    expect(host.querySelector('[role=alert]')?.textContent).toContain('Try again');
  });
  expect(host.querySelector('form')).toBeNull();
});

vi.mock('../components/PhotoReview', () => ({
  Preview: () => null,
  PhotoReview: ({ file, finish }: { file: File; finish: (file: File) => void }) => (
    <button onClick={() => finish(file)}>Keep original</button>
  ),
}));
vi.mock('@/shared/services/upload-service', () => ({
  uploadMenuItemImage: vi.fn(),
  deleteMenuItemImage: vi.fn(),
}));

it('retries only the remaining photos without resubmitting dish details', async () => {
  const { uploadMenuItemImage } = await import('@/shared/services/upload-service');
  const upload = vi.mocked(uploadMenuItemImage);
  const photo = { id: 'one', url: '/one.jpg', isPrimary: true, menuItemId: item.id, sortOrder: 0 };
  upload.mockResolvedValueOnce(photo).mockRejectedValueOnce(new Error('offline'))
    .mockResolvedValueOnce({ ...photo, id: 'two', isPrimary: false });
  await openEditor(async () => item);
  await vi.waitFor(async () => {
    await flushQueries();
    expect(host.querySelector<HTMLInputElement>('[name=name]')?.value).toBe(item.name);
  });
  const files = ['one.jpg', 'two.jpg'].map(name => new File(['dish'], name, { type: 'image/jpeg' }));
  const input = host.querySelector<HTMLInputElement>('input[type=file]')!;
  Object.defineProperty(input, 'files', { value: { length: 2, item: (i: number) => files[i] } });
  await act(async () => { input.dispatchEvent(new Event('change', { bubbles: true })); });
  for (let i = 0; i < files.length; i++) {
    await act(async () => {
      Array.from(host.querySelectorAll('button')).find(b => b.textContent === 'Keep original')!.click();
    });
  }
  const save = host.querySelector<HTMLButtonElement>('button[type=submit]')!;
  expect(save.disabled).toBe(false);
  await act(async () => save.click());
  expect(upload).toHaveBeenCalledTimes(2);
  await act(async () => save.click());
  expect(upload.mock.calls.map(([, file]) => file.name)).toEqual(['one.jpg', 'two.jpg', 'two.jpg']);
});
