import { afterEach, expect, it, vi } from 'vitest';
import { manageRequest, sendSubmission } from './api';
import { apiFetch } from '@/api/client';

vi.mock('@/api/client', () => ({ apiFetch: vi.fn() }));
import { matchesSubmission, readSubmission, rememberSubmission, startSubmission } from './pendingSubmission';

afterEach(() => { vi.unstubAllGlobals(); sessionStorage.clear(); });

it('resumes at the acknowledged offset and publishes with the original submission key', async () => {
  const fetch = vi.fn()
    .mockResolvedValueOnce(Response.json({ status: 'active', offset: 2 }))
    .mockResolvedValueOnce(Response.json({ status: 'active', offset: 5 }))
    .mockResolvedValueOnce(Response.json({ status: 'uploaded' }));
  vi.stubGlobal('fetch', fetch);
  const progress = vi.fn();
  await sendSubmission('link', 'original', new File(['hello'], 'note.txt'), progress);
  const calls: [string, RequestInit][] = fetch.mock.calls;
  const requests = calls.map(([, init]) => init);
  expect(requests.map(req => req.method)).toEqual(['POST', 'PATCH', 'PUT']);
  expect(requests.every(req => new Headers(req.headers).get('X-Submission-Key') === 'original' && req.credentials === 'omit')).toBe(true);
  expect(new Headers(requests[1].headers).get('Upload-Offset')).toBe('2');
  expect((requests[1].body as Blob).size).toBe(3);
  expect(progress.mock.calls).toEqual([[2], [5]]);
});

it('recovers an existing completion receipt without sending the file again', async () => {
  const fetch = vi.fn().mockResolvedValue(Response.json({ status: 'uploaded' }));
  vi.stubGlobal('fetch', fetch);
  await sendSubmission('link', 'original', new File(['done'], 'done.txt'), vi.fn());
  expect(fetch).toHaveBeenCalledTimes(1);
});

it('stores a per-link key and checks the original selection before resuming', () => {
  const file = new File(['abc'], 'data', { lastModified: 10 });
  const saved = startSubmission(file);
  rememberSubmission('first', saved);
  expect(readSubmission('first')).toEqual(saved);
  expect(readSubmission('second')).toBeNull();
  expect(matchesSubmission(file, saved)).toBe(true);
  expect(matchesSubmission(new File(['abc'], 'data', { lastModified: 11 }), saved)).toBe(false);
  rememberSubmission('first', null);
  expect(readSubmission('first')).toBeNull();
});

it('lists all of the owner’s requests at the space root and scopes nested folders', async () => {
  const api = vi.mocked(apiFetch);
  api.mockResolvedValue(Response.json([]));
  await manageRequest(4, '/');
  await manageRequest(4, '/team');
  expect(api).toHaveBeenNthCalledWith(1, '/api/spaces/4/files/file-requests?folder=&scope=space', {});
  expect(api).toHaveBeenNthCalledWith(2, '/api/spaces/4/files/file-requests?folder=team', {});
});
