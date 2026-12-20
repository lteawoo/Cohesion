import { App } from 'antd';
import { fireEvent, render, screen, within } from '@testing-library/react';
import { expect, it, vi } from 'vitest';
import { apiFetch } from '@/api/client';
import TrashExplorer from './TrashExplorer';

vi.mock('@/api/client', () => ({ apiFetch: vi.fn() }));
vi.mock('@/stores/spaceStore', () => {
  const spaces = [{ id: 1, space_name: 'Lab', can_write_files: true }];
  return { useSpaceStore: (select: (state: { spaces: typeof spaces }) => unknown) => select({ spaces }) };
});
vi.mock('react-i18next', async (original) => {
  const t = (key: string) => key;
  return { ...await original<typeof import('react-i18next')>(), useTranslation: () => ({ t }) };
});

it('identifies same-name items by path on narrow screens and confirms only the selected item', async () => {
  const items = ['first', 'second'].map((folder, id) => ({
    id: id + 1, itemName: 'notes.txt', originalPath: folder + '/notes.txt',
    deletedAt: '2026-12-17T00:00:00Z', deletedBy: 'user', itemSize: 123, isDir: false,
  }));
  vi.mocked(apiFetch).mockResolvedValue(Response.json({ items }));
  render(<App><TrashExplorer /></App>);
  const path = await screen.findByText('second/notes.txt');
  expect(within(path.closest('td')!).getByText('notes.txt')).toBeTruthy();
  fireEvent.click(within(path.closest('tr')!).getByRole('checkbox'));
  for (const action of ['restore', 'permanentDelete']) {
    fireEvent.click(screen.getByText('trashExplorer.' + action));
    const dialog = within(await screen.findByRole('dialog'));
    expect(dialog.getByText('second/notes.txt')).toBeTruthy();
    expect(dialog.queryByText('first/notes.txt')).toBeNull();
    fireEvent.click(dialog.getByText('folderContent.cancel'));
  }
  expect(apiFetch).toHaveBeenCalledTimes(1);
});
