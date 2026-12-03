import { act, renderHook } from '@testing-library/react';
import { beforeEach, expect, it, vi } from 'vitest';
import { useWorkerHistory } from './useWorkerHistory';
import type { LibraryJob } from './useLibraryActivity';

const session = vi.hoisted(() => ({ user: { id: 7 } }));
vi.mock('@/features/auth/useAuth', () => ({ useAuth: () => session }));

function completed(id: string): LibraryJob {
  return { id, kind: 'scan', spaceId: 1, spaceName: 'Library', status: 'completed', scope: 'album', currentPath: '',
    completed: 2, discovered: 2, total: 2, failed: 0, failurePaths: [], startedAt: '2026-12-04T02:00:00Z', finishedAt: '2026-12-04T02:01:00Z' };
}

beforeEach(() => {
  session.user = { id: 7 };
  localStorage.clear();
});

it('keeps finished results dismissed after a poll and reload, scoped to the account', () => {
  const rows = [completed('scan-1'), completed('thumbnail-2')];
  const hook = renderHook(() => useWorkerHistory(rows));
  act(() => hook.result.current.dismissJob('scan-1'));
  expect(hook.result.current.recentJobs).toEqual(rows.slice(1));
  hook.unmount();
  const next = renderHook(() => useWorkerHistory([...rows]));
  expect(next.result.current.recentJobs).toEqual(rows.slice(1));
  act(() => next.result.current.clearJobs());
  expect(next.result.current.recentJobs).toEqual([]);
  session.user = { id: 8 };
  next.rerender();
  expect(next.result.current.recentJobs).toEqual(rows);
  session.user = { id: 7 };
  next.rerender();
  expect(next.result.current.recentJobs).toEqual([]);
});

it('preserves new results and handles another tab clearing personal history', () => {
  const old = completed('scan-3');
  const hook = renderHook(({ rows }) => useWorkerHistory(rows), { initialProps: { rows: [old] } });
  act(() => hook.result.current.clearJobs());
  const newer = { ...old, finishedAt: '2026-12-04T02:02:00Z' };
  hook.rerender({ rows: [old, newer] });
  expect(hook.result.current.recentJobs).toEqual([newer]);
  act(() => {
    localStorage.clear();
    window.dispatchEvent(new StorageEvent('storage', {key:null}));
  });
  expect(hook.result.current.recentJobs).toEqual([old, newer]);
});
