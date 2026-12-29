import { App, ConfigProvider } from 'antd';
import { render } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { expect, it, vi } from 'vitest';
import { apiFetch } from '@/api/client';
import TrashExplorer from './TrashExplorer';

vi.mock('@/api/client', () => ({ apiFetch: vi.fn() }));
const library = vi.hoisted(() => ({ spaces: [{ id: 1, space_name: 'Lab', can_write_files: true }] }));
vi.mock('@/stores/spaceStore', () => ({
  useSpaceStore: (select: (state: typeof library) => unknown) => select(library),
}));
vi.mock('react-i18next', async (original) => {
  const t = (key: string) => key;
  return { ...await original<typeof import('react-i18next')>(), useTranslation: () => ({ t }) };
});

it.each(['restore', 'permanentDelete'])('identifies the selected mobile trash item before %s', async (action: string) => {
  const user = userEvent.setup();
  const items = ['first', 'second'].map((folder, id) => ({
    id: id + 1, itemName: 'notes.txt', originalPath: folder + '/notes.txt',
    deletedAt: '2026-12-17T00:00:00Z', deletedBy: 'user', itemSize: 123, isDir: false,
  }));
  vi.mocked(apiFetch).mockClear().mockResolvedValue(Response.json({ items }));
  render(<App><TrashExplorer /></App>);
  const path = await vi.waitFor(() => {
    const node = Array.from(document.querySelectorAll('td bdi')).find(el => el.textContent === 'second/notes.txt');
    expect(node).toBeTruthy();
    return node!;
  });
  expect(path.closest('td')?.querySelector('strong')?.textContent).toBe('notes.txt');
  await user.click(path.closest('tr')!.querySelector('input')!);
  const button = (key: string) => Array.from(document.querySelectorAll('button')).find(el => el.textContent === key)!;
  await user.click(button('trashExplorer.' + action));
  const dialog = document.querySelector('[role="dialog"]');
  expect(dialog?.textContent).toContain('second/notes.txt');
  expect(dialog?.textContent).not.toContain('first/notes.txt');
  await user.click(button('folderContent.cancel'));
  expect(apiFetch).toHaveBeenCalledTimes(1);
});

const rows = [1, 2, 3].map(id => ({
  id, itemName: 'note' + id + '.txt', originalPath: 'docs/note' + id + '.txt',
  deletedAt: '2026-12-17T00:00:00Z', deletedBy: 'user', itemSize: 123, isDir: false,
}));

const trashPage = () => (
  <ConfigProvider theme={{ token: { motion: false } }}>
    <App><TrashExplorer /></App>
  </ConfigProvider>
);

async function startRestore(all = true) {
  const user = userEvent.setup();
  const view = render(trashPage());
  await view.findByText(rows[0].originalPath);
  const buttons = (name: string) => vi.waitFor(() => {
    const button = Array.from(document.querySelectorAll('button')).find(el => el.textContent === name);
    expect(button, name).toBeTruthy();
    return button!;
  });
  const box = view.container.querySelector<HTMLInputElement>(all ? 'thead input' : 'tbody input');
  await user.click(box!);
  const restore = await buttons('trashExplorer.restore');
  expect(restore.disabled).toBe(false);
  await user.click(restore);
  const confirm = await buttons('folderContent.restore');
  return { user, view, confirm, buttons };
}

it('restores only conflicting IDs on retry, reports a partial failure and refreshes the list', async () => {
  const api = vi.mocked(apiFetch).mockReset()
    .mockResolvedValueOnce(Response.json({ items: rows }))
    .mockResolvedValueOnce(Response.json({
      succeeded: [{ id: 1 }], failed: [
        { id: 2, code: 'destination_exists' },
        { id: 3, originalPath: rows[2].originalPath, reason: 'blocked' },
      ],
    }))
    .mockResolvedValueOnce(Response.json({ succeeded: [{ id: 2 }] }))
    .mockResolvedValueOnce(Response.json({ items: [rows[2]] }));
  const { user, view, confirm, buttons } = await startRestore();
  await user.click(confirm);
  await user.click(await view.findByText('trashExplorer.rename'));
  await user.click(await buttons('trashExplorer.apply'));
  await vi.waitFor(() => expect(api).toHaveBeenCalledTimes(4));
  expect(api.mock.calls[2][0]).toBe('/api/spaces/1/files/trash-restore');
  expect(JSON.parse(String(api.mock.calls[2][1]?.body))).toEqual({ ids: [2], conflictPolicy: 'rename' });
  expect(await view.findByText(/blocked/)).toBeTruthy();
  await vi.waitFor(() => expect(view.queryByRole('checkbox', { name: 'Lab / ' + rows[0].originalPath })).toBeNull());
  expect(view.getByRole('checkbox', { name: 'Lab / ' + rows[2].originalPath })).toBeTruthy();
});

it('stops a conflict retry when write permission is withdrawn', async () => {
  const api = vi.mocked(apiFetch).mockReset()
    .mockResolvedValueOnce(Response.json({ items: [rows[0]] }))
    .mockResolvedValueOnce(Response.json({ failed: [{ id: 1, code: 'destination_exists' }] }))
    .mockResolvedValue(Response.json({ items: [] }));
  const { user, view, confirm } = await startRestore();
  await user.click(confirm);
  await view.findAllByText('trashExplorer.conflictPolicyTitle');
  const saved = library.spaces;
  try {
    library.spaces = saved.map(space => ({ ...space, can_write_files: false }));
    view.rerender(trashPage());
    await vi.waitFor(() => expect(view.queryAllByRole('dialog')).toHaveLength(0));
    expect(api.mock.calls.filter(([url]: unknown[]) => String(url).endsWith('/trash-restore'))).toHaveLength(1);
    expect(view.queryByText(rows[0].originalPath)).toBeNull();
  } finally {
    library.spaces = saved;
  }
});

it('closes the pending confirmation and hides rows on loss of write permission', async () => {
  vi.mocked(apiFetch).mockReset().mockResolvedValueOnce(Response.json({ items: rows }));
  const { view } = await startRestore(false);
  const saved = library.spaces;
  try {
    library.spaces = saved.map(space => ({ ...space, can_write_files: false }));
    view.rerender(trashPage());
    expect(view.queryByText('trashExplorer.restore')).toBeNull();
    await vi.waitFor(() => expect(view.queryByRole('dialog')).toBeNull());
    expect(view.queryByText(rows[0].originalPath)).toBeNull();
    expect(apiFetch).toHaveBeenCalledOnce();
  } finally {
    library.spaces = saved;
  }
});
