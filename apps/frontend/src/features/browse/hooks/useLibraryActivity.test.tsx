import { act, renderHook } from '@testing-library/react';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { apiFetch } from '@/api/client';
import { useSpaceStore } from '@/stores/spaceStore';
import { useLibraryActivity } from './useLibraryActivity';

vi.mock('@/api/client', () => ({ apiFetch: vi.fn() }));
const session = vi.hoisted(() => ({ user: null as { id: number; permissions: string[] } | null }));
vi.mock('@/features/auth/useAuth', () => ({ useAuth: () => session }));

function report(revision: number, previewRevision = 0, spaceId = 3) {
  return Response.json({ spaces: [{ spaceId, revision, previewRevision, offline: false }], active: [], recent: [] });
}
const advance = (ms: number) => act(async () => { await vi.advanceTimersByTimeAsync(ms); });

beforeEach(() => {
  vi.useFakeTimers();
  vi.mocked(apiFetch).mockReset();
  session.user = { id: 1, permissions: ['file.read'] };
  useSpaceStore.getState().clearSpaces();
});
afterEach(() => { vi.useRealTimers(); });

it('polls once globally and invalidates folder and preview revisions independently', async () => {
  const refresh = vi.fn().mockResolvedValue(undefined);
  const preview = vi.fn();
  window.addEventListener('cohesion:previews-changed', preview);
  try {
    vi.mocked(apiFetch).mockResolvedValueOnce(report(1)).mockResolvedValueOnce(report(1))
      .mockResolvedValueOnce(report(2, 0)).mockResolvedValueOnce(report(2, 1));
    renderHook(() => useLibraryActivity(3, refresh));
    await advance(0);
    expect(refresh).toHaveBeenCalledTimes(1);
    expect(preview.mock.calls[0][0].detail).toBe(3);
    await advance(5000);
    expect(refresh).toHaveBeenCalledTimes(1);
    expect(preview).toHaveBeenCalledTimes(1);
    await advance(5000);
    expect(refresh).toHaveBeenCalledTimes(2);
    await advance(5000);
    expect(refresh).toHaveBeenCalledTimes(2);
    expect(preview).toHaveBeenCalledTimes(2);
    expect(apiFetch).toHaveBeenCalledTimes(4);
    expect(apiFetch).toHaveBeenLastCalledWith('/api/library/activity', expect.any(Object));
  } finally { window.removeEventListener('cohesion:previews-changed', preview); }
});

it('clears protected snapshots on logout, account change, permission loss and remount', async () => {
  const refresh = vi.fn();
  let resolve!: (response: Response) => void;
  vi.mocked(apiFetch).mockResolvedValueOnce(report(1))
    .mockImplementationOnce(() => new Promise(done => { resolve = done; }))
    .mockResolvedValueOnce(report(4, 1, 9));
  const { result, rerender, unmount } = renderHook(() => useLibraryActivity(undefined, refresh));
  await advance(0);
  expect(result.current.report?.spaces[0].spaceId).toBe(3);
  await advance(5000);
  session.user = null;
  rerender();
  expect(result.current.report).toBeUndefined();
  session.user = { id: 2, permissions: ['file.read'] };
  rerender();
  await act(async () => { resolve(report(7)); });
  expect(result.current.report?.spaces[0].spaceId).toBe(9);
  expect(refresh).not.toHaveBeenCalled();
  session.user.permissions = [];
  rerender();
  expect(result.current.report).toBeUndefined();
  unmount();
  const next = renderHook(() => useLibraryActivity(undefined, refresh));
  expect(next.result.current.report).toBeUndefined();
});

it('discards inaccessible results while a membership change or failed refresh is pending', async () => {
  const refresh = vi.fn();
  vi.mocked(apiFetch).mockResolvedValueOnce(report(1)).mockResolvedValueOnce(new Response(null, { status: 403 }));
  useSpaceStore.setState({ spaces: [{ id: 3, space_name: 'Library' }] });
  const { result } = renderHook(() => useLibraryActivity(undefined, refresh));
  await advance(0);
  expect(result.current.report?.spaces[0].spaceId).toBe(3);
  act(() => useSpaceStore.getState().clearSpaces());
  expect(result.current.report).toBeUndefined();
  await advance(0);
  expect(result.current.unavailable).toBe(true);
});
