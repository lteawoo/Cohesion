import { render } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it, vi } from 'vitest';
import type { FileNode } from '../../types';
import FolderContentGrid from './FolderContentGrid';

vi.mock('react-i18next', async (original) => ({
  ...await original<typeof import('react-i18next')>(),
  useTranslation: () => ({
    t: (key: string) => key,
  }),
}));

const noop = vi.fn();

function buildRecord(overrides: Partial<FileNode>): FileNode {
  return {
    name: 'item',
    path: '/item',
    isDir: false,
    modTime: '2026-03-01T00:00:00.000Z',
    size: 128,
    ...overrides,
  };
}

function renderGrid(dataSource: FileNode[], onItemDoubleClick: (path: string) => void) {
  return render(
    <FolderContentGrid
      dataSource={dataSource}
      loading={false}
      selectedItems={new Set()}
      dragOverFolder={null}
      onItemClick={noop}
      onItemDoubleClick={onItemDoubleClick}
      onContextMenu={noop}
      onItemDragStart={noop}
      onItemDragEnd={noop}
      onFolderDragOver={noop}
      onFolderDragLeave={noop}
      onFolderDrop={noop}
      disableDraggable
      disableDrop
    />
  );
}

describe('FolderContentGrid', () => {
  it('opens a folder with a keyboard in grid view', async () => {
    const user = userEvent.setup();
    const open = vi.fn();
    renderGrid([buildRecord({name: 'docs',path:'/docs',isDir:true})], open);
    await user.tab();
    await user.keyboard('{Enter}');
    expect(open).toHaveBeenCalledWith('/docs');
  });

  it('does not forward external file drops onto read-only folder cards', () => {
    const view = renderGrid([buildRecord({ name: 'docs', isDir: true })], vi.fn());
    noop.mockClear();
    view.getByText('docs').dispatchEvent(new Event('drop', { bubbles: true }));
    expect(noop).not.toHaveBeenCalled();
  });

  it('calls onItemDoubleClick for file cards', async () => {
    const user = userEvent.setup();
    const onItemDoubleClick = vi.fn();
    const file = buildRecord({ name: 'draft.md', path: '/draft.md', isDir: false });

    const { getByText } = renderGrid([file], onItemDoubleClick);
    await user.dblClick(getByText('draft.md'));

    expect(onItemDoubleClick).toHaveBeenCalledWith('/draft.md');
  });

  it('keeps folder double click callback behavior', async () => {
    const user = userEvent.setup();
    const onItemDoubleClick = vi.fn();
    const folder = buildRecord({ name: 'archive', path: '/archive', isDir: true, size: 0 });

    const { getByText } = renderGrid([folder], onItemDoubleClick);
    await user.dblClick(getByText('archive'));

    expect(onItemDoubleClick).toHaveBeenCalledWith('/archive');
  });
});
