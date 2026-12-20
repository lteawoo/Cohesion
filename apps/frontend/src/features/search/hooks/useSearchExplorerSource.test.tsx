import { act, renderHook } from '@testing-library/react';
import type { ReactNode } from 'react';
import { MemoryRouter, useSearchParams } from 'react-router';
import type { SearchFilesResponse } from '../types';
import { afterEach, expect, it, vi } from 'vitest';
import { searchFiles } from '@/features/search/api/searchApi';
import { useSpaceStore } from '@/stores/spaceStore';
import { useSearchExplorerSource } from './useSearchExplorerSource';

vi.mock('@/features/search/api/searchApi', () => ({ searchFiles: vi.fn() }));
vi.mock('react-i18next', async (importOriginal) => {
  const t = (key: string) => key;
  return {
    ...await importOriginal<typeof import('react-i18next')>(),
    useTranslation: () => ({ t }),
  };
});

function SearchRoute({ children }: { children: ReactNode }) {
  return <MemoryRouter initialEntries={['/search?q=recording']}>{children}</MemoryRouter>;
}

afterEach(() => {
  useSpaceStore.getState().clearSpaces();
  vi.mocked(searchFiles).mockReset();
});

const first = {
  name: 'recording.mp3', path: 'recording.mp3', parentPath: '', isDir: false,
  size: 1, modTime: '', spaceId: 7, spaceName: 'Shared',
};

it('keeps the previous page after failure and drops revoked spaces and duplicates on retry', async () => {
  useSpaceStore.setState({ spaces: [{ id: 7, space_name: 'Shared' }, { id: 8, space_name: 'Private' }] });
  const other = { ...first, spaceId: 8, spaceName: 'Private' };
  const last = { ...other, name: 'next.mp3', path: 'next.mp3' };
  vi.mocked(searchFiles)
    .mockResolvedValueOnce({ items: [first, other], limit: 80, hasMore: true, nextCursor: 'token' })
    .mockRejectedValueOnce(new Error('offline'))
    .mockResolvedValueOnce({ items: [other, last], limit: 80, hasMore: false, readableSpaceIds: [8] });
  const { result } = renderHook(() => useSearchExplorerSource(true), { wrapper: SearchRoute });
  await vi.waitFor(() => expect(result.current.canLoadMore).toBe(true));
  act(() => result.current.loadMore());
  await vi.waitFor(() => expect(result.current.errorMessage).toBe('offline'));
  expect(result.current.results).toEqual([first, other]);
  act(() => result.current.loadMore());
  await vi.waitFor(() => expect(result.current.results).toEqual([other, last]));
  expect(result.current.hasMore).toBe(false);
  expect(vi.mocked(searchFiles).mock.calls.map((call: Parameters<typeof searchFiles>) => call[2]?.after)).toEqual([undefined, 'token', 'token']);
});

it('ignores a slow response after changing filters for the same query', async () => {
  useSpaceStore.setState({ spaces: [{ id: 7, space_name: 'Shared' }] });
  let finish!: (value: SearchFilesResponse) => void;
  vi.mocked(searchFiles)
    .mockImplementationOnce(() => new Promise(resolve => { finish = resolve; }))
    .mockResolvedValueOnce({ items: [], limit: 80, hasMore: false });
  const { result } = renderHook(() => ({ source: useSearchExplorerSource(true), change: useSearchParams()[1] }), { wrapper: SearchRoute });
  act(() => result.current.change({ q: 'recording', kind: 'folder' }));
  await act(async () => finish({ items: [first], limit: 80, hasMore: false }));
  expect(result.current.source.results).toEqual([]);
  expect(vi.mocked(searchFiles).mock.calls[1][2]?.conditions).toContain('kind=folder');
});

it('removes results from a space when refreshed access no longer includes it', async () => {
  const shared = { id: 7, space_name: 'Shared' };
  const personal = { id: 8, space_name: 'Personal' };
  const recording = {
    name: 'recording.mp3',
    path: 'recording.mp3',
    parentPath: '',
    isDir: false,
    size: 1,
    modTime: '',
  };
  const sharedResult = { ...recording, spaceId: shared.id, spaceName: shared.space_name };
  const personalResult = { ...recording, spaceId: personal.id, spaceName: personal.space_name };
  useSpaceStore.setState({ spaces: [shared, personal] });
  vi.mocked(searchFiles).mockResolvedValueOnce({ items: [sharedResult, personalResult], limit: 80, hasMore: false });

  const { result } = renderHook(() => useSearchExplorerSource(true), { wrapper: SearchRoute });
  await vi.waitFor(() => expect(result.current.results).toEqual([sharedResult, personalResult]));

  act(() => useSpaceStore.setState({ spaces: [personal] }));
  expect(result.current.results).toEqual([personalResult]);
  expect(result.current.resultCount).toBe(1);
});
