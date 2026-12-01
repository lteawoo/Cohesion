import { act, renderHook } from '@testing-library/react';
import type { ReactNode } from 'react';
import { MemoryRouter } from 'react-router';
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
