import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { apiFetch } from '@/api/client';
import { recoverLegacyTransfers } from '@/features/browse/hooks/recoverLegacyTransfers';
import { setTransferAccount, useTransferCenterStore, type UploadTransferItem } from './transferCenterStore';

vi.mock('@/api/client', () => ({ apiFetch: vi.fn() }));
const state = useTransferCenterStore.getState;
const item: UploadTransferItem = {
  id: 'transfer', name: 'resume.txt', status: 'uploading', kind: 'upload', updatedAt: Date.now(),
  spaceId: 5, total: 120, loaded: 15, progressPercent: 12, message: 'private failure message',
  resume: { sessionId: 'sess', targetPath: 'inbox', lastModified: 7 },
};
const recover = () => recoverLegacyTransfers(state().runtime, vi.fn());
const restart = (ownerId = 1) => {
  sessionStorage.clear();
  useTransferCenterStore.setState({ ownerId: null, transfers: [] });
  setTransferAccount(ownerId);
};
beforeEach(() => {
  localStorage.clear();
  restart();
  state().upsertTransfer(item);
});
afterEach(() => {
  vi.restoreAllMocks();
  vi.resetAllMocks();
  setTransferAccount(null);
  localStorage.clear();
});

it('only restores after matching server confirmation and removes a completed entry', async () => {
  expect(JSON.stringify(localStorage)).not.toContain('private failure message');
  restart(2);
  await recover();
  expect(apiFetch).not.toHaveBeenCalled();
  restart();
  vi.mocked(apiFetch).mockRejectedValueOnce(new TypeError('offline'))
    .mockResolvedValueOnce(Response.json({ id: 'other', offset: 10, status: 'active' }))
    .mockResolvedValueOnce(Response.json({ id: 'sess', offset: 60, status: 'active' }));
  await recover();
  await recover();
  expect(state().transfers).toEqual([]);
  await recover();
  expect(state().transfers[0]).toMatchObject({ status: 'failed', loaded: 60, progressPercent: 50, resume: item.resume });
  await recover();
  expect(apiFetch).toHaveBeenCalledTimes(3);
  state().upsertTransfer({ ...item, status: 'completed', resume: undefined });
  expect(localStorage.length).toBe(0);
});

it('removes canceled, dismissed, expired and signed out entries', async () => {
  expect(localStorage.length).toBe(1);
  state().upsertTransfer({ ...item, status: 'canceled' });
  expect(localStorage.length).toBe(0);
  state().upsertTransfer(item);
  state().dismissTransfer(item.id);
  expect(localStorage.length).toBe(0);
  state().upsertTransfer(item);
  restart();
  vi.mocked(apiFetch).mockResolvedValueOnce(new Response(null, { status: 404 }));
  await recover();
  expect(localStorage.length).toBe(0);
  state().upsertTransfer(item);
  setTransferAccount(null);
  expect(localStorage.length).toBe(0);
});

it('ignores corrupt or old records and works when durable storage is unavailable', async () => {
  state().upsertTransfer({ ...item, id: 'old', updatedAt: Date.now() - 86400001 });
  localStorage.setItem(localStorage.key(0)!, '{');
  restart();
  await recover();
  expect(apiFetch).not.toHaveBeenCalled();
  vi.spyOn(window, 'localStorage', 'get').mockImplementation(() => { throw new Error('blocked'); });
  state().upsertTransfer(item);
  expect(state().transfers[0].id).toBe(item.id);
});
