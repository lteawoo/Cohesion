import { App } from 'antd';
import { render } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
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
