import userEvent from '@testing-library/user-event';
import { act, render } from '@testing-library/react';
import { Grid } from 'antd';
import { afterEach, expect, it, vi } from 'vitest';
import type { ViewMode } from '../types';
import type { SearchFileResult } from '@/features/search/types';
import CollectionFileView from './CollectionFileView';

vi.mock('react-i18next', async original => ({
  ...await original<typeof import('react-i18next')>(),
  useTranslation: () => ({ t: (key: string) => key }),
}));
afterEach(() => vi.restoreAllMocks());

function item(spaceId: number, path: string, isDir = false): SearchFileResult {
  return { spaceId, spaceName: String(spaceId), name: path || 'Root', path, parentPath: '', isDir, size: 40, modTime: '' };
}

it.each(['grid', 'table'] as const)('selects across date groups and downloads original space/path records in %s', async (mode: ViewMode) => {
  const user = userEvent.setup();
  vi.spyOn(Grid, 'useBreakpoint').mockReturnValue({ lg: true });
  const file = item(1, 'same.txt');
  const duplicate = item(2, 'same.txt');
  const folder = item(2, 'docs', true);
  const root = item(2, '', true);
  const onDownload = vi.fn();
  const onDownloadSelection = vi.fn();
  const props = { viewMode: mode, onOpen: vi.fn(), onOpenFolder: vi.fn(), onDownload, onDownloadSelection,
    groups: [{ label: 'Today', items: [file] }, { label: 'Yesterday', items: [duplicate, folder, root] }] };
  const view = render(<CollectionFileView {...props} />);
  const cells = view.container.querySelectorAll<HTMLElement>('[data-explorer-item]');
  await user.click(cells[0]);
  await user.keyboard('{Shift>}');
  await user.click(cells[2]);
  await user.keyboard('{/Shift}');
  await user.click(view.getByRole('button', { name: 'browseMenu.download' }));
  expect(onDownloadSelection).toHaveBeenCalledWith([file, duplicate, folder]);
  await user.keyboard('{Control>}');
  await user.click(cells[3]);
  await user.keyboard('{/Control}');
  expect(view.queryByRole('button', { name: 'browseMenu.download' })).toBeNull();
  await user.click(cells[2]);
  await user.click(view.getByRole('button', { name: 'browseMenu.folderDownloadZip' }));
  expect(onDownload).toHaveBeenCalledWith(folder);
  cells[2].focus();
  await user.keyboard('{Escape}');
  expect(view.container.querySelector('.collection-selection')).toBeNull();
  cells[1].focus();
  await user.keyboard('{Enter}');
  expect(props.onOpen).toHaveBeenCalledWith(duplicate);
});

it('cancels selection on scrolling and suppresses open after a mobile long press', () => {
  vi.useFakeTimers();
  try {
    vi.spyOn(Grid, 'useBreakpoint').mockReturnValue({ lg: false });
    const file = item(1, 'notes.txt');
    const onOpen = vi.fn();
    const view = render(<CollectionFileView viewMode="grid" groups={[{ items: [file] }]}
      onOpen={onOpen} onOpenFolder={vi.fn()} />);
    const card = view.getByRole('button', { name: file.name });
    const touch = (type: string) => act(() => {
      card.dispatchEvent(new Event(type, { bubbles: true }));
    });
    touch('touchstart');
    touch('touchmove');
    act(() => vi.advanceTimersByTime(600));
    expect(card.getAttribute('aria-pressed')).toBe('false');
    touch('touchstart');
    act(() => vi.advanceTimersByTime(600));
    touch('touchend');
    act(() => card.click());
    expect(card.getAttribute('aria-pressed')).toBe('true');
    expect(onOpen).not.toHaveBeenCalled();
    act(() => view.getByRole('button', { name: 'folderContent.clearSelection' }).click());
    touch('touchstart');
    touch('touchend');
    act(() => card.click());
    expect(onOpen).toHaveBeenCalledWith(file);
  } finally {
    vi.useRealTimers();
  }
});
