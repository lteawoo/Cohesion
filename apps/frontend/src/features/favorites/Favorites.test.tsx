import { act, render } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter, Route, Routes } from 'react-router';
import { beforeEach, expect, it, vi } from 'vitest';
import { apiFetch } from '@/api/client';
import { useSpaceStore } from '@/stores/spaceStore';
import { useBrowseStore } from '@/stores/browseStore';
import type { SearchFileResult } from '@/features/search/types';
import Favorites from './Favorites';

const session = vi.hoisted(() => ({ id: 11 }));
vi.mock('@/features/auth/useAuth', () => ({ useAuth: () => ({ user: { id: session.id, permissions: ['file.read'] } }) }));
vi.mock('@/api/client', () => ({ apiFetch: vi.fn() }));
vi.mock('@/features/browse/hooks/useLibraryActivity', () => ({ useLibraryActivity: () => ({}) }));
vi.mock('@/features/browse/hooks/useFileOperations', () => ({ useFileOperations: () => ({}) }));
vi.mock('@/features/browse/components/FolderContent/ExplorerStatusBar', () => ({ default: () => null }));
vi.mock('@/features/browse/components/FilePreview/FilePreview', () => ({
  default: ({ file, spaceId, onClose }: { file: SearchFileResult; spaceId: number; onClose: () => void }) =>
    <div role="dialog">{spaceId} {file.path}<button onClick={onClose}>Close</button></div>,
}));
vi.mock('react-i18next', async (original) => ({ ...await original<typeof import('react-i18next')>(), useTranslation: () => ({
  t: (key: string, options?: { name?: string; path?: string }) => options?.name ? key + ' ' + options.name : options?.path || key,
}) }));

const spaces = [{ id: 2, space_name: 'North' }, { id: 3, space_name: 'South' }];
function item(spaceId: number, isDir = false): SearchFileResult {
  const name = isDir ? 'Images' : 'notes.txt';
  return { name, path: 'work/' + name, parentPath: 'work', spaceId, spaceName: spaceId === 2 ? 'North' : 'South',
    size: 10, isDir, modTime: '2026-01-01T00:00:00Z' };
}
function page() {
  return <MemoryRouter initialEntries={['/favorites']}><Routes>
    <Route path="/favorites" element={<Favorites />} /><Route path="/" element={<div>Explorer</div>} />
  </Routes></MemoryRouter>;
}
beforeEach(() => {
  session.id = 11;
  vi.mocked(apiFetch).mockReset();
  useSpaceStore.setState({ spaces, isLoading: false });
  useBrowseStore.getState().clearContent();
});

it('opens same-named files in the right space and returns to the list; a folder opens in the explorer', async () => {
  const user = userEvent.setup();
  vi.mocked(apiFetch).mockImplementation(async () => Response.json({items: [item(2),item(3),item(3,true)]}));
  const view = render(page());
  const [, south] = await view.findAllByRole('button', { name: 'notes.txt' });
  const viewport = south.closest('.recent-home-scroll')!;
  viewport.scrollTop = 180;
  south.focus();
  await user.keyboard('{Enter}');
  expect(view.getByRole('dialog').textContent).toContain('3 work/notes.txt');
  await user.click(view.getByText('Close'));
  expect(viewport.scrollTop).toBe(180);
  expect(document.activeElement).toBe(south);
  view.getByRole('button', {name:'Images'}).focus();
  await user.keyboard('{Enter}');
  expect(await view.findByText('Explorer')).toBeTruthy();
  expect(useBrowseStore.getState().selectedSpace?.id).toBe(3);
  expect(useBrowseStore.getState().selectedPath).toBe('work/Images');
});

it('unpins an entry by account-scoped API without deleting the file', async () => {
  const user = userEvent.setup();
  let pinned = true;
  vi.mocked(apiFetch).mockImplementation(async (_input: RequestInfo | URL, init?: RequestInit) => {
    if (init?.method === 'DELETE') {
      expect(JSON.parse(String(init.body))).toEqual({spaceId: 2, path: 'work/notes.txt'});
      pinned = false;
      return new Response(null, {status:204});
    }
    return Response.json({items:pinned ? [item(2)] : []});
  });
  const view = render(page());
  await user.click(await view.findByRole('button', {name: 'browseMenu.itemActions notes.txt'}));
  await user.click(await view.findByRole('menuitem', {name: /favorites.remove/}));
  expect(await view.findByText('favorites.empty')).toBeTruthy();
});

it('drops the prior account and revoked spaces and keeps open content during a temporary read failure', async () => {
  const user = userEvent.setup();
  let status = 200;
  vi.mocked(apiFetch).mockImplementation(async () => status === 200 ?
    Response.json({items: session.id === 11 ? [item(2)] : []}) : new Response(null,{status}));
  const view = render(page());
  (await view.findByRole('button',{name:'notes.txt'})).focus();
  await user.keyboard('{Enter}');
  status = 503;
  await act(async () => { window.dispatchEvent(new Event('focus')); });
  expect(view.queryByRole('dialog')).toBeTruthy();
  await act(async () => { useSpaceStore.setState({spaces:[spaces[1]]}); });
  expect(view.queryByRole('dialog')).toBeNull();
  status = 200;
  session.id = 12;
  await act(async () => { view.rerender(page()); });
  expect(await view.findByText('favorites.empty')).toBeTruthy();
  expect(view.queryByText('notes.txt')).toBeNull();
});
