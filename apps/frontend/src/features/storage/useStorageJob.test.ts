import { act, renderHook } from '@testing-library/react';
import { it, vi, expect } from 'vitest';
import { apiFetch } from '@/api/client';
import { useStorageJob } from './useStorageJob';

vi.mock('@/api/client', () => ({ apiFetch: vi.fn() }));
vi.mock('@/features/auth/useAuth', () => ({
  useAuth: () => ({ user: { id: 1, permissions: ['file.read', 'space.read'] } }),
}));
vi.mock('@/stores/browseStore', () => ({ useBrowseStore: {} }));
it('rechecks only counters on focus and clears expired or revoked reports', async () => {
  const report = { files: [], spaces: [] };
  const ready = { id: 'run.1', state: 'ready' };
  const api = vi
    .mocked(apiFetch)
    .mockResolvedValueOnce(Response.json({ ...ready, report }))
    .mockResolvedValueOnce(Response.json(ready))
    .mockResolvedValueOnce(Response.json({ ...ready, id: 'run.2' }))
    .mockResolvedValueOnce(Response.json({ ...ready, id: 'run.2', report }))
    .mockResolvedValueOnce(new Response(null, { status: 403 }));
  const { result } = renderHook(() => useStorageJob());
  await vi.waitFor(() => expect(result.current.job?.id).toBe('run.1'));
  const focus = () =>
    act(async () => {
      window.dispatchEvent(new Event('focus'));
    });
  await focus();
  expect(api).toHaveBeenCalledTimes(2);
  expect(api.mock.calls[1][0]).toBe('/api/library/storage?summary=1');
  expect(result.current.job?.report).toEqual(report);
  await focus();
  expect(result.current.job?.id).toBe('run.2');
  expect(api).toHaveBeenCalledTimes(4);
  await focus();
  expect(result.current.job).toBeUndefined();
});
