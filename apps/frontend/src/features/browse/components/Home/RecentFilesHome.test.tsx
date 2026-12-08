import { act, render } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter } from 'react-router';
import { beforeEach, expect, it, vi } from 'vitest';
import { useSpaceStore } from '@/stores/spaceStore';
import { useBrowseStore } from '@/stores/browseStore';
import { apiFetch } from '@/api/client';
import type { RecentFile } from './useRecentFiles';
import RecentFilesHome from './RecentFilesHome';

const session = vi.hoisted(() => ({ id: 11 }));
vi.mock('@/features/auth/useAuth', () => ({ useAuth: () => ({ user: { id: session.id, permissions: ['file.read'] } }) }));
vi.mock('@/api/client', () => ({ apiFetch: vi.fn() }));
vi.mock('react-i18next', async (original) => ({ ...await original<typeof import('react-i18next')>(), useTranslation: () => ({
  t: (key: string, options?: { path: string }) => options?.path || key, i18n: { language: 'en' },
}) }));
vi.mock('../FilePreview/FilePreview', () => ({
  default: ({ file, spaceId, onClose }: { file: RecentFile; spaceId: number; onClose: () => void }) =>
    <div role="dialog">{spaceId} {file.path}<button onClick={onClose}>Close</button></div>,
}));

const spaces = [{ id: 2, space_name: 'North' }, { id: 3, space_name: 'South' }];
function file(name: string, spaceId = 2): RecentFile {
  return { name, spaceId, path: 'folder/' + name, parentPath: 'folder', spaceName: spaceId === 2 ? 'North' : 'South',
    modTime: new Date(0).toISOString(), eventTime: new Date().toISOString(), size: 10, isDir: false };
}
function home(revisions = '1') {
  return <MemoryRouter><RecentFilesHome revisions={revisions} onDownload={vi.fn()} /></MemoryRouter>;
}
beforeEach(() => {
  localStorage.clear();
  vi.mocked(apiFetch).mockReset();
  useSpaceStore.setState({ spaces, isLoading: false });
  useBrowseStore.getState().clearContent();
  session.id = 11;
});

it('opens matching paths from different spaces, restores focus and scroll, and opens the containing folder separately', async () => {
  const user = userEvent.setup();
  vi.mocked(apiFetch).mockImplementation(async (path: RequestInfo | URL) => Response.json({
    items: String(path).endsWith('added') ? [file('notes.txt'), file('notes.txt', 3)] : [],
  }));
  const view = render(home());
  const [, south] = await view.findAllByRole('button', { name: 'notes.txt' });
  const scroll = south.closest('.recent-home-scroll')!;
  scroll.scrollTop = 180;
  south.focus();
  await user.keyboard('{Enter}');
  expect(view.getByRole('dialog').textContent).toContain('3 folder/notes.txt');
  await user.click(view.getByText('Close'));
  expect(view.queryByRole('dialog')).toBeNull();
  expect(scroll.scrollTop).toBe(180);
  expect(document.activeElement).toBe(south);
  await user.click(view.getByRole('button', { name: 'South / folder' }));
  expect(useBrowseStore.getState().selectedSpace?.id).toBe(3);
  expect(useBrowseStore.getState().selectedPath).toBe('folder');
});

it('remembers the tab per account and never renders the previous account history after a switch', async () => {
  const user = userEvent.setup();
  vi.mocked(apiFetch).mockImplementation(async (path: RequestInfo | URL) =>
    Response.json({ items: String(path).endsWith('opened') ? [file('personal.txt')] : [] }));
  const view = render(home());
  await user.click(view.getByRole('tab', { name: 'recentHome.opened' }));
  expect(await view.findByRole('button', { name: 'personal.txt' })).toBeTruthy();
  session.id = 12;
  view.rerender(home());
  expect(view.queryByText('personal.txt')).toBeNull();
  expect(view.getByRole('tab', { name: 'recentHome.added' }).getAttribute('aria-selected')).toBe('true');
  session.id = 11;
  view.rerender(home());
  expect(view.getByRole('tab', { name: 'recentHome.opened' }).getAttribute('aria-selected')).toBe('true');
  expect(await view.findByRole('button', { name: 'personal.txt' })).toBeTruthy();
});

it('retains an open viewer through a transient refresh failure and clears the list on denied access', async () => {
  const user = userEvent.setup();
  vi.mocked(apiFetch).mockResolvedValueOnce(Response.json({ items: [file('shared.txt')] }));
  const view = render(home());
  (await view.findByRole('button', { name: 'shared.txt' })).focus();
  await user.keyboard('{Enter}');
  vi.mocked(apiFetch).mockResolvedValueOnce(new Response(null, { status: 503 }));
  await act(async () => { window.dispatchEvent(new Event('focus')); });
  expect(view.getByRole('dialog').textContent).toContain('shared.txt');
  vi.mocked(apiFetch).mockResolvedValueOnce(new Response(null, { status: 403 }));
  await act(async () => { window.dispatchEvent(new Event('cohesion:space-access-denied')); });
  expect(view.queryByRole('dialog')).toBeNull();
  expect(view.queryByText('shared.txt')).toBeNull();
  expect(view.getByRole('status').textContent).toContain('recentHome.failed');
});

it('refreshes new entries on a catalog revision and filters withdrawn spaces immediately', async () => {
  vi.mocked(apiFetch).mockResolvedValueOnce(Response.json({ items: [] }));
  const view = render(home());
  await view.findByText('recentHome.emptyAdded');
  vi.mocked(apiFetch).mockResolvedValueOnce(Response.json({ items: [file('new.txt')] }));
  view.rerender(home('2'));
  expect(await view.findByRole('button', { name: 'new.txt' })).toBeTruthy();
  act(() => useSpaceStore.setState({ spaces: [] }));
  expect(view.queryByText('new.txt')).toBeNull();
});

it('refreshes the selected history on a successful viewer open and rechecks an empty result', async () => {
  localStorage.setItem('cohesion.home.tab.11', 'opened');
  vi.mocked(apiFetch).mockResolvedValueOnce(Response.json({ items: [file('old.txt')] }));
  const view = render(home());
  await view.findByText('old.txt');
  vi.mocked(apiFetch).mockResolvedValueOnce(Response.json({ items: [] }));
  await act(async () => { window.dispatchEvent(new Event('cohesion:recent-opened')); });
  expect(view.queryByText('old.txt')).toBeNull();
  expect(view.getByText('recentHome.emptyOpened')).toBeTruthy();
});

it('keeps recent event days and times in album and table views with an independent selection per tab', async () => {
  const user = userEvent.setup();
  const today = file('current.txt');
  const yesterday = new Date(today.eventTime);
  yesterday.setDate(yesterday.getDate() - 1);
  const past = { ...file('older.txt'), eventTime: yesterday.toISOString() };
  vi.mocked(apiFetch).mockImplementation(async (path: RequestInfo | URL) => Response.json({
    items: String(path).endsWith('opened') ? [past] : String(path).endsWith('added') ? [today, past] : [],
  }));
  const view = render(home());
  const card = await view.findByRole('button', { name: today.name });
  const panel: HTMLElement = view.getByRole('tabpanel');
  expect(Array.from(panel.querySelectorAll('h2'), node => node.textContent))
    .toEqual(['recentHome.today', 'recentHome.yesterday']);
  card.focus();
  await user.keyboard(' ');
  expect(view.getByTestId('selection-info').textContent).toContain(today.name);
  await user.click(view.getByRole('button', { name: 'folderContentToolbar.tableView' }));
  expect(panel.querySelectorAll('table')).toHaveLength(2);
  expect(Array.from(panel.querySelectorAll('time'), time => time.dateTime)).toEqual([today.eventTime, past.eventTime]);
  expect(view.getByTestId('selection-info').textContent).toContain(today.name);
  await user.click(view.getByRole('tab', { name: 'recentHome.opened' }));
  await view.findByText(past.name);
  expect(view.queryByTestId('selection-info')).toBeNull();
  expect(panel.querySelectorAll('table')).toHaveLength(1);
});

it('opens a continue item outside the recent tab, keeps the viewer on completion, and refreshes on return', async () => {
  const user = userEvent.setup();
  const book = { ...file('comic.cbz', 3), kind: 'page', position: 4, total: 10 };
  let candidates = [book];
  vi.mocked(apiFetch).mockImplementation(async (path: RequestInfo | URL) => Response.json({
    items: String(path).endsWith('continue') ? candidates : [],
  }));
  const view = render(home());
  const card = await view.findByRole('button', { name: /comic.cbz/ });
  expect(view.getByText('recentHome.emptyAdded')).toBeTruthy();
  const progress = card.querySelector('[role="progressbar"]');
  expect(progress?.getAttribute('aria-valuenow')).toBe('4');
  expect(progress?.getAttribute('aria-valuemax')).toBe('10');
  expect(card.querySelector('.continue-cover')).toBeTruthy();
  await user.click(card);
  expect(view.getByRole('dialog').textContent).toContain('3 folder/comic.cbz');
  candidates = [];
  await act(async () => { window.dispatchEvent(new Event('cohesion:progress-saved')); });
  expect(view.getByRole('dialog')).toBeTruthy();
  await user.click(view.getByText('Close'));
  expect(view.queryByRole('heading', { name: 'recentHome.continue' })).toBeNull();
  expect(view.getByRole('tab', { name: 'recentHome.added' }).getAttribute('aria-selected')).toBe('true');
});
