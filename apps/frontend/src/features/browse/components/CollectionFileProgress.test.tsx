import { act, render } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import type { SearchFileResult } from '@/features/search/types';
import '@/i18n';
import CollectionFileView from './CollectionFileView';
import { useFileProgress, type ProgressFile } from '../hooks/useFileProgress';

vi.mock('../hooks/useFileProgress', () => ({
  useFileProgress: vi.fn((files: ProgressFile[]) => (spaceId: number, path: string) => {
    if (!files.some(file => file.spaceId === spaceId && file.path === path) || spaceId !== 1) return;
    if (path === 'book') return { kind: 'page', position: 42, total: 180 };
    if (path === 'film.bin') return { kind: 'video', position: 1394, total: 3510 };
  }),
}));
vi.mock('./FileThumbnail', () => ({ FileThumbnail: () => null }));
afterEach(() => vi.unstubAllGlobals());

function file(spaceId: number, name: string, isDir = false): SearchFileResult {
  return { spaceId, spaceName: String(spaceId), name, path: name, parentPath: '', isDir, size: 40, modTime: '2026-05-01T10:00:00Z' };
}

it('looks up original visible files across sections and preserves account progress in both views', () => {
  let intersect: (entries: Partial<IntersectionObserverEntry>[]) => void;
  const observe = vi.fn<(target: Element) => void>();
  vi.stubGlobal('IntersectionObserver', class {
    constructor(callback: typeof intersect) { intersect = callback; }
    observe = observe;
    disconnect() {}
  });
  const first = file(1, 'film.bin');
  const duplicate = file(2, 'film.bin');
  const book = file(1, 'book');
  const album = file(1, 'album.mp3');
  const props = { onOpen: vi.fn(), onOpenFolder: vi.fn(), groups: [
    { label: 'Today', items: [first, duplicate, album] },
    { label: 'Yesterday', items: [book, file(1, 'folder.cbz', true)] },
  ] };
  const view = render(<CollectionFileView {...props} viewMode="grid" />);
  expect(view.queryByRole('progressbar')).toBeNull();
  expect(observe).toHaveBeenCalledTimes(4);
  const visible = () => act(() => intersect(observe.mock.calls.map(([target]: [Element]) => ({ target, isIntersecting: true }))));
  visible();
  const toTarget = ({ spaceId, path, size, modTime }: SearchFileResult) => ({ spaceId, path, size, modTime });
  expect(vi.mocked(useFileProgress).mock.lastCall?.[0]).toEqual([first, duplicate, album, book].map(toTarget));
  const bars = view.getAllByRole('progressbar');
  expect(bars).toHaveLength(2);
  expect(bars[0].getAttribute('aria-valuetext')).toBe('23:14 / 58:30');
  expect(bars[1].getAttribute('aria-valuetext')).toBe('42 / 180쪽');
  expect(view.getAllByRole('button', { name: first.name })[1].hasAttribute('aria-describedby')).toBe(false);
  observe.mockClear();
  view.rerender(<CollectionFileView {...props} viewMode="table" />);
  visible();
  expect(view.getByText('42 / 180쪽')).toBeTruthy();
  expect(view.getAllByText('23:14 / 58:30')).toHaveLength(1);
});
