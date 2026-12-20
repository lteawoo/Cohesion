import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { FileNode } from '@/features/browse/types';
import type { Space } from '@/features/space/types';
import { apiFetch } from '@/api/client';
import { useSpaceStore } from './spaceStore';
import { useBrowseStore } from './browseStore';

vi.mock('@/api/client', () => ({
  apiFetch: vi.fn(),
}));

const sampleContent: FileNode[] = [
  {
    name: 'report.txt',
    path: 'docs/report.txt',
    isDir: false,
    modTime: '2026-03-06T10:00:00.000Z',
    size: 128,
  },
];

function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: {
      'Content-Type': 'application/json',
    },
  });
}

describe('useBrowseStore.reconcileSelectedSpace', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    useBrowseStore.getState().clearContent();
    useSpaceStore.setState({ spaces: [{ id: 1, space_name: 'Alpha' }, { id: 2, space_name: 'Beta' }] });
    useBrowseStore.setState({
      selectedPath: 'docs',
      selectedSpace: { id: 1, space_name: 'Alpha' },
      content: sampleContent,
      isLoading: false,
      error: null,
      treeRefreshVersion: 0,
      treeInvalidationTargets: [],
      trashOpenRequest: null,
    });
  });

  it('replaces selectedSpace with the latest space object by id', () => {
    const refreshedSpaces: Space[] = [{ id: 1, space_name: 'Alpha Renamed' }];

    useBrowseStore.getState().reconcileSelectedSpace(refreshedSpaces);

    expect(useBrowseStore.getState().selectedSpace?.space_name).toBe('Alpha Renamed');
    expect(useBrowseStore.getState().selectedPath).toBe('docs');
    expect(useBrowseStore.getState().content).toEqual(sampleContent);
  });

  it('uses the matching listing for activity changes and keeps unchanged objects', async () => {
    const state = useBrowseStore.getState();
    const initial = jsonResponse(sampleContent);
    initial.headers.set('X-Cohesion-Listing', 'first');
    const added = { ...sampleContent[0], name: 'a', path: 'docs/a' };
    const partial = jsonResponse({ base: 'first', remove: [], put: [{ index: 0, file: added }] });
    partial.headers.set('X-Cohesion-Listing', 'second');
    vi.mocked(apiFetch).mockResolvedValueOnce(initial).mockResolvedValueOnce(partial)
      .mockResolvedValueOnce(jsonResponse({ base: 'second', remove: [], put: [] }));
    await state.fetchSpaceContents(1, 'docs');
    const original = useBrowseStore.getState().content[0];
    await state.fetchSpaceContents(1, 'docs', true);
    const updated = useBrowseStore.getState().content;
    expect(new Headers(vi.mocked(apiFetch).mock.calls[1][1]?.headers).get('X-Cohesion-Listing')).toBe('first');
    expect(updated).toEqual([added, original]);
    expect(updated[1]).toBe(original);
    await state.fetchSpaceContents(1, 'docs', true);
    expect(useBrowseStore.getState().content).toBe(updated);
  });

  it('restores a recent listing immediately and replaces it after revalidation', async () => {
    const state = useBrowseStore.getState();
    vi.mocked(apiFetch).mockResolvedValueOnce(jsonResponse(sampleContent));
    await state.fetchSpaceContents(1, 'docs');
    state.setPath('elsewhere');
    state.setPath('/docs/');
    expect(useBrowseStore.getState()).toMatchObject({ content: sampleContent, isLoading: false });
    vi.mocked(apiFetch).mockResolvedValueOnce(jsonResponse([]));
    const check = state.fetchSpaceContents(1, 'docs');
    expect(useBrowseStore.getState().isLoading).toBe(false);
    await check;
    expect(useBrowseStore.getState().content).toEqual([]);
    expect(apiFetch).toHaveBeenCalledTimes(2);
  });

  it.each(['session', 'revoked', 'changed', 'expired', 'tree', 'space'])('drops cached rows after %s', async (reason: string) => {
    const state = useBrowseStore.getState();
    vi.mocked(apiFetch).mockResolvedValueOnce(jsonResponse(sampleContent));
    await state.fetchSpaceContents(1, 'docs');
    state.setPath('elsewhere');
    if (reason === 'session') state.clearContent();
    if (reason === 'revoked') {
      vi.mocked(apiFetch).mockResolvedValueOnce(jsonResponse({}, 403));
      await state.fetchSpaceContents(1, 'elsewhere');
    }
    if (reason === 'tree') state.invalidateTree();
    if (reason === 'space') state.reconcileSelectedSpace([]);
    if (reason === 'changed') {
      vi.mocked(apiFetch).mockResolvedValueOnce(jsonResponse([]));
      await state.fetchSpaceContents(1, 'elsewhere', 'changed');
    }
    const clock = vi.spyOn(Date, 'now');
    try {
      if (reason === 'expired') clock.mockReturnValue(Date.now() + 31000);
      state.setPath('docs', state.selectedSpace);
      expect(useBrowseStore.getState()).toMatchObject({ content: [], isLoading: true });
    } finally {
      clock.mockRestore();
    }
  });

  it('shares an active listing and skips parsing after navigation', async () => {
    const state = useBrowseStore.getState();
    let finish!: (value: Response) => void;
    vi.mocked(apiFetch).mockReturnValueOnce(new Promise(resolve => { finish = resolve; }));
    const first = state.fetchSpaceContents(1, 'docs');
    const duplicate = state.fetchSpaceContents(1, '/docs/');
    const background = state.fetchSpaceContents(1, 'docs', true);
    const response = jsonResponse(sampleContent);
    const parse = vi.spyOn(response, 'json');
    state.setPath('other');
    finish(response);
    await Promise.all([first, duplicate, background]);
    expect(apiFetch).toHaveBeenCalledTimes(1);
    expect(vi.mocked(apiFetch).mock.calls[0][1]?.signal?.aborted).toBe(true);
    expect(parse).not.toHaveBeenCalled();
  });

  it('prioritizes direct navigation and refresh after a write', async () => {
    const state = useBrowseStore.getState();
    vi.mocked(apiFetch).mockImplementation(async () => jsonResponse(sampleContent));
    const background = state.fetchSpaceContents(1, 'docs', true);
    const direct = state.fetchSpaceContents(1, 'docs');
    const changed = state.fetchSpaceContents(1, 'docs', 'changed');
    await Promise.all([background, direct, changed]);
    expect(vi.mocked(apiFetch).mock.calls.map((call: Parameters<typeof apiFetch>) => call[1]?.signal?.aborted)).toEqual([true, true, false]);
    expect(useBrowseStore.getState().content).toEqual(sampleContent);
    expect(useBrowseStore.getState().isLoading).toBe(false);
  });

  it('discards an outstanding folder listing after navigating to another space', async () => {
    let finish!: (response: Response) => void;
    vi.mocked(apiFetch).mockReturnValueOnce(new Promise(resolve => { finish = resolve; }));
    const oldRequest = useBrowseStore.getState().fetchSpaceContents(1, 'docs');
    useBrowseStore.getState().setPath('', { id: 2, space_name: 'Beta', can_write_files: false });
    finish(jsonResponse(sampleContent));
    await oldRequest;
    expect(useBrowseStore.getState().selectedSpace?.id).toBe(2);
    expect(useBrowseStore.getState().content).toEqual([]);
  });

  it('keeps the new folder listing after a previous request returns late', async () => {
    const state = useBrowseStore.getState();
    let finishOld!: (response: Response) => void;
    vi.mocked(apiFetch).mockReturnValueOnce(new Promise(resolve => { finishOld = resolve; }));
    const oldRequest = state.fetchSpaceContents(1, 'docs');
    state.setPath('reports');
    const newContent = [{ ...sampleContent[0], path: 'reports/report.txt' }];
    vi.mocked(apiFetch).mockResolvedValueOnce(jsonResponse(newContent));
    await state.fetchSpaceContents(1, 'reports');
    finishOld(jsonResponse(sampleContent));
    await oldRequest;

    expect(useBrowseStore.getState().selectedPath).toBe('reports');
    expect(useBrowseStore.getState().content).toEqual(newContent);
  });

  it('ignores an outstanding listing and future refreshes after access is revoked', async () => {
    const state = useBrowseStore.getState();
    let finish!: (response: Response) => void;
    vi.mocked(apiFetch).mockReturnValueOnce(new Promise(resolve => { finish = resolve; }));
    const pending = state.fetchSpaceContents(1, 'docs');
    state.reconcileSelectedSpace([]);
    finish(jsonResponse(sampleContent));
    await pending;
    await state.fetchSpaceContents(1, 'docs');

    expect(apiFetch).toHaveBeenCalledTimes(1);
    expect(useBrowseStore.getState().selectedSpace).toBeUndefined();
    expect(useBrowseStore.getState().content).toEqual([]);
  });

  it('clears formerly listed contents when the selected folder becomes inaccessible', async () => {
    vi.mocked(apiFetch).mockResolvedValueOnce(jsonResponse({ message: 'Permission denied' }, 403));
    await useBrowseStore.getState().fetchSpaceContents(1, 'docs');

    expect(useBrowseStore.getState().selectedPath).toBe('docs');
    expect(useBrowseStore.getState().content).toEqual([]);
    expect(useBrowseStore.getState().error).toBeTruthy();
  });

  it('clears browse state when the selected space disappears from the shared list', () => {
    useBrowseStore.getState().reconcileSelectedSpace([]);

    expect(useBrowseStore.getState().selectedSpace).toBeUndefined();
    expect(useBrowseStore.getState().selectedPath).toBe('');
    expect(useBrowseStore.getState().content).toEqual([]);
  });
});

describe('useBrowseStore browse error normalization', () => {
  const expectedBrowsePermissionGuidance = '현재 서버가 이 위치를 읽을 수 없습니다. 해당 위치 접근 권한을 부여한 뒤 다시 시도하세요.';

  beforeEach(() => {
    vi.clearAllMocks();
    useSpaceStore.setState({
      spaces: [{ id: 7, space_name: 'Workspace' }],
      selectedSpace: undefined,
      isLoading: false,
      error: null,
    });
    useBrowseStore.setState({
      selectedPath: '',
      selectedSpace: undefined,
      content: [],
      isLoading: false,
      error: null,
      treeRefreshVersion: 0,
      treeInvalidationTargets: [],
      trashOpenRequest: null,
    });
  });

  it('normalizes system browse permission failures for content loading', async () => {
    vi.mocked(apiFetch).mockResolvedValueOnce(jsonResponse({ message: 'Permission denied' }, 403));

    await useBrowseStore.getState().fetchSystemContents('/private/tmp');

    expect(useBrowseStore.getState().error?.message).toBe(expectedBrowsePermissionGuidance);
  });

  it('normalizes space browse permission failures for content loading', async () => {
    useBrowseStore.getState().setPath('secret', { id: 7, space_name: 'Workspace' });
    vi.mocked(apiFetch).mockResolvedValueOnce(jsonResponse({ message: 'Permission denied' }, 403));

    await useBrowseStore.getState().fetchSpaceContents(7, 'secret');

    expect(useBrowseStore.getState().error?.message).toBe(expectedBrowsePermissionGuidance);
  });

  it('keeps unrelated browse failures unchanged', async () => {
    vi.mocked(apiFetch).mockResolvedValueOnce(jsonResponse({ message: 'Forbidden by policy' }, 403));

    await useBrowseStore.getState().fetchSystemContents('/policy');

    expect(useBrowseStore.getState().error?.message).toBe('Forbidden by policy');
  });
});
