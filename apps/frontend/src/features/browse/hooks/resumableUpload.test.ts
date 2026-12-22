import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { apiFetch } from '@/api/client';
import { useTransferCenterStore, type UploadTransferItem } from '@/stores/transferCenterStore';
import { sendResumableUpload } from './resumableUpload';

vi.mock('@/api/client', () => ({ apiFetch: vi.fn() }));
const request = vi.mocked(apiFetch);
const file = new File(['hello'], 'a.txt');
const item: UploadTransferItem = {
  id: 'transfer', kind: 'upload', name: file.name, spaceId: 1, updatedAt: 1,
  status: 'uploading', loaded: 0, total: 5, progressPercent: 0,
  resume: { sessionId: 's', targetPath: '', lastModified: file.lastModified },
};
const active = (offset: number) => Response.json({ id: 's', status: 'active', offset });
const completed = () => Response.json({ id: 's', status: 'uploaded', filename: file.name });
const send = (signal = new AbortController().signal) => sendResumableUpload(item, file, signal, vi.fn());
beforeEach(() => {
  vi.useFakeTimers();
  useTransferCenterStore.getState().upsertTransfer(item);
});
afterEach(() => {
  vi.useRealTimers();
  vi.resetAllMocks();
  useTransferCenterStore.getState().reset();
});

it('confirms lost chunk and completion responses before writing again', async () => {
  request.mockResolvedValueOnce(active(0)).mockRejectedValueOnce(new TypeError('lost'))
    .mockResolvedValueOnce(active(5)).mockResolvedValueOnce(new Response(null, { status: 503 }))
    .mockResolvedValueOnce(completed());
  const result = expect(send()).resolves.toMatchObject({ status: 'uploaded' });
  await vi.runAllTimersAsync();
  await result;
  expect(request.mock.calls.map((call: Parameters<typeof apiFetch>) => call[1]?.method ?? 'GET'))
    .toEqual(['GET', 'PATCH', 'GET', 'POST', 'GET']);
});

it('wakes on online and stops after three recovery attempts', async () => {
  request.mockRejectedValue(new TypeError('offline'));
  const result = expect(send()).rejects.toThrow('offline');
  await vi.advanceTimersByTimeAsync(0);
  window.dispatchEvent(new Event('online'));
  await vi.advanceTimersByTimeAsync(0);
  expect(request).toHaveBeenCalledTimes(2);
  await vi.runAllTimersAsync();
  await result;
  expect(request).toHaveBeenCalledTimes(4);
});

it('cancels recovery and never retries denied requests', async () => {
  request.mockResolvedValueOnce(active(0)).mockRejectedValueOnce(new TypeError('offline'));
  const controller = new AbortController();
  const result = expect(send(controller.signal)).rejects.toMatchObject({ name: 'AbortError' });
  await vi.advanceTimersByTimeAsync(0);
  controller.abort();
  await result;
  request.mockResolvedValueOnce(new Response(null, { status: 403 }));
  await expect(send()).rejects.toMatchObject({ status: 403 });
  await vi.runAllTimersAsync();
  expect(request).toHaveBeenCalledTimes(3);
});

it('pauses between chunks and permits cancellation while waiting', async () => {
  const store = useTransferCenterStore.getState();
  request.mockImplementationOnce(async () => {
    store.setUploadsPaused(true);
    return active(0);
  }).mockResolvedValueOnce(active(5)).mockResolvedValueOnce(completed());
  const sending = send();
  await vi.advanceTimersByTimeAsync(0);
  expect(request).toHaveBeenCalledTimes(1);
  store.setUploadsPaused(false);
  await expect(sending).resolves.toMatchObject({ status: 'uploaded' });
  store.setUploadsPaused(true);
  const controller = new AbortController();
  const canceled = expect(send(controller.signal)).rejects.toMatchObject({ name: 'AbortError' });
  controller.abort();
  await canceled;
  expect(request).toHaveBeenCalledTimes(3);
});
