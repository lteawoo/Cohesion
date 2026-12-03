import { act, renderHook } from '@testing-library/react';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { apiFetch } from '@/api/client';
import { useSpaceJobs } from './useSpaceJobs';

vi.mock('@/api/client', () => ({ apiFetch: vi.fn() }));

function status(revision: number) {
  return new Response(JSON.stringify({ revision, scanning: false, offline: false, discovered: 1,
    pending: 0, running: 0, completed: 0, failed: 0, failures: [], folders: [], updatedAt: '' }));
}

beforeEach(() => { vi.useFakeTimers(); vi.mocked(apiFetch).mockReset(); });
afterEach(() => { vi.useRealTimers(); });

it('refreshes only on a new directory revision and drops late responses after a space change', async () => {
  const refresh = vi.fn().mockResolvedValue(undefined);
  let finish: ((response: Response) => void) | undefined;
  vi.mocked(apiFetch).mockResolvedValueOnce(status(1)).mockResolvedValueOnce(status(1))
    .mockResolvedValueOnce(status(2)).mockImplementationOnce(() => new Promise(resolve => { finish = resolve; }))
    .mockResolvedValueOnce(status(4));
  const { result, rerender } = renderHook(({ id }) => useSpaceJobs(id, refresh), { initialProps: { id: 3 } });
  await act(async () => { await vi.advanceTimersByTimeAsync(0); });
  expect(refresh).toHaveBeenCalledTimes(1);
  await act(async () => { await vi.advanceTimersByTimeAsync(5000); });
  expect(refresh).toHaveBeenCalledTimes(1);
  await act(async () => { await vi.advanceTimersByTimeAsync(5000); });
  expect(refresh).toHaveBeenCalledTimes(2);
  await act(async () => { await vi.advanceTimersByTimeAsync(5000); });
  rerender({ id: 5 });
  expect(result.current.jobs).toBeUndefined();
  await act(async () => { finish?.(status(20)); await vi.advanceTimersByTimeAsync(0); });
  expect(result.current.jobs?.revision).toBe(4);
  expect(refresh).toHaveBeenCalledTimes(3);
});

it('signals thumbnail retry only after the server accepts it', async () => {
  const receive = vi.fn();
  window.addEventListener('cohesion:library-retry', receive);
  try {
    vi.mocked(apiFetch).mockResolvedValueOnce(status(5)).mockResolvedValueOnce(new Response(null, { status: 403 }))
      .mockResolvedValueOnce(new Response(null, { status: 204 })).mockResolvedValueOnce(status(6));
    const { result } = renderHook(() => useSpaceJobs(7, vi.fn().mockResolvedValue(undefined)));
    await act(async () => { await vi.advanceTimersByTimeAsync(0); });
    await expect(result.current.retry()).rejects.toThrow();
    expect(receive).not.toHaveBeenCalled();
    await act(async () => { await result.current.retry(); });
    expect(vi.mocked(apiFetch)).toHaveBeenCalledWith('/api/spaces/7/jobs/retry', { method: 'POST' });
    expect(receive.mock.calls[0][0].detail).toBe(7);
  } finally {
    window.removeEventListener('cohesion:library-retry', receive);
  }
});
