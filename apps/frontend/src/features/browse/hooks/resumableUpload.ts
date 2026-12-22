import type { TransferRuntime } from './transferRuntime';
import { readFileOperationError } from '../fileOperationError';
import i18n from '@/i18n';
import { apiFetch } from '@/api/client';
import { useTransferCenterStore, waitForUploads } from '@/stores/transferCenterStore';
import type { UploadTransferItem } from '@/stores/transferCenterStore';
import type { UploadConflictPolicy, UploadResult } from './transferOperationsShared';

export const RESUMABLE_UPLOAD_THRESHOLD = 8 * 1024 * 1024;
const CHUNK_BYTES = 4 * 1024 * 1024;

export function findUpload(id: string): UploadTransferItem | undefined {
  return useTransferCenterStore.getState().transfers.find((item): item is UploadTransferItem => item.id === id && item.kind === 'upload');
}

function sessionUrl(item: UploadTransferItem) {
  const base = `/api/spaces/${item.spaceId}/files/upload-sessions`;
  return item.resume?.sessionId ? `${base}?id=${encodeURIComponent(item.resume.sessionId)}` : base;
}

interface SessionResponse {
  id: string;
  status: 'active' | 'uploaded' | 'skipped';
  filename?: string;
  offset: number;
}

async function sessionResponse(response: Response): Promise<SessionResponse> {
  if (!response.ok) {
    const message = await readFileOperationError(response, response.statusText);
    throw Object.assign(new Error(message), { status: response.status });
  }
  return response.json();
}

export async function checkUploadSessions(runtime: TransferRuntime) {
  if (runtime.checkingSessions || runtime.session.signal.aborted) return;
  runtime.checkingSessions = true;
  try {
    await refreshFailedUploads(runtime.session.signal);
  } finally {
    runtime.checkingSessions = false;
  }
}

async function refreshFailedUploads(signal: AbortSignal) {
  for (const item of useTransferCenterStore.getState().transfers) {
    if (signal.aborted) return;
    if (item.kind !== 'upload' || item.status !== 'failed' || !item.resume?.sessionId || !item.spaceId) continue;
    try {
      const response = await apiFetch(sessionUrl(item), { signal });
      if (response.status === 404) {
        if (!signal.aborted && findUpload(item.id) === item) {
          useTransferCenterStore.getState().upsertTransfer({
            ...item, status: 'expired', resume: undefined, message: i18n.t('fileOperations.resumeSessionExpired'),
          });
        }
        continue;
      }
      const receipt = await sessionResponse(response);
      if (signal.aborted || findUpload(item.id) !== item || receipt.id !== item.resume.sessionId) continue;
      if (receipt.status === 'uploaded' || receipt.status === 'skipped') {
        useTransferCenterStore.getState().upsertTransfer({
          ...item, status: 'completed', loaded: item.total, progressPercent: 100, resume: undefined, message: undefined,
        });
      }
    } catch {
      // The next online event can confirm the session after a network failure.
    }
  }
}

export async function cancelSession(item: UploadTransferItem, signal: AbortSignal): Promise<UploadResult | undefined> {
  if (!item.resume?.sessionId) return;
  const response = await apiFetch(sessionUrl(item), { method: 'DELETE', signal });
  if (response.status === 404 || response.status === 204) return;
  const result = await sessionResponse(response);
  if (result.status !== 'active') return { status: result.status, filename: result.filename ?? item.name };
}

function waitForRetry(signal: AbortSignal, delay: number) {
  signal.throwIfAborted();
  return new Promise<void>((resolve, reject) => {
    const finish = () => {
      clearTimeout(timer);
      window.removeEventListener('online', finish);
      signal.removeEventListener('abort', finish);
      if (signal.aborted) reject(signal.reason);
      else resolve();
    };
    const timer = setTimeout(finish, delay);
    window.addEventListener('online', finish);
    signal.addEventListener('abort', finish);
  });
}

export async function sendResumableUpload(
  item: UploadTransferItem, file: File, signal: AbortSignal,
  onOffset: (offset: number) => void, conflictPolicy?: UploadConflictPolicy
): Promise<UploadResult> {
  for (let attempt = 0; ; attempt++) {
    if (useTransferCenterStore.getState().uploadsPaused) await waitForUploads(signal);
    signal.throwIfAborted();
    try {
      return await uploadAttempt(item, file, signal, onOffset, conflictPolicy);
    } catch (error) {
      signal.throwIfAborted();
      const status = error instanceof Error && 'status' in error ? error.status : undefined;
      const retryable = error instanceof TypeError || [408, 500, 502, 503, 504].includes(Number(status));
      const current = findUpload(item.id);
      if (!retryable || attempt >= 3 || !current?.resume?.sessionId) throw error;
      // Always read the server offset or completion receipt before another write.
      item = current;
      await waitForRetry(signal, 500 * 2 ** attempt);
    }
  }
}

async function uploadAttempt(
  item: UploadTransferItem, file: File, signal: AbortSignal,
  onOffset: (offset: number) => void, conflictPolicy?: UploadConflictPolicy
): Promise<UploadResult> {
  const resume = item.resume!;
  const url = sessionUrl(item);
  let state = await sessionResponse(await apiFetch(url, resume.sessionId ? { signal } : {
    method: 'POST', signal,
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ path: resume.targetPath, filename: file.name, size: file.size, conflictPolicy }),
  }));
  signal.throwIfAborted();
  if (resume.sessionId && state.id !== resume.sessionId) throw new Error('Invalid upload session');
  if (state.status !== 'active') return { status: state.status, filename: state.filename ?? file.name };
  if (!state.id || !Number.isSafeInteger(state.offset) || state.offset < 0 || state.offset > file.size) throw new Error('Invalid upload session');
  signal.throwIfAborted();
  const active = { ...item, resume: { ...resume, sessionId: state.id } };
  useTransferCenterStore.getState().upsertTransfer(active);
  const activeUrl = sessionUrl(active);
  onOffset(state.offset);
  while (state.offset < file.size) {
    if (useTransferCenterStore.getState().uploadsPaused) await waitForUploads(signal);
    signal.throwIfAborted();
    const end = Math.min(state.offset + CHUNK_BYTES, file.size);
    const response = await apiFetch(activeUrl, {
      method: 'PATCH', signal,
      headers: { 'Upload-Offset': String(state.offset), 'Content-Type': 'application/octet-stream' },
      body: file.slice(state.offset, end),
    });
    // A concurrent or retried request may already have advanced this session.
    if (response.status === 409) {
      const confirmed = await sessionResponse(await apiFetch(activeUrl, { signal }));
      if (confirmed.status !== 'active') return { status: confirmed.status, filename: confirmed.filename ?? file.name };
      if (!Number.isSafeInteger(confirmed.offset) || confirmed.offset <= state.offset || confirmed.offset > file.size) throw new Error('Upload offset mismatch');
      state = confirmed;
    } else {
      state = await sessionResponse(response);
      if (state.status !== 'active' || state.offset !== end) throw new Error('Invalid upload offset');
    }
    onOffset(state.offset);
  }
  const policy = conflictPolicy ? `&conflictPolicy=${conflictPolicy}` : '';
  if (useTransferCenterStore.getState().uploadsPaused) await waitForUploads(signal);
  signal.throwIfAborted();
  const result = await sessionResponse(await apiFetch(activeUrl + policy, { method: 'POST', signal }));
  if (result.status === 'active') throw new Error('Upload was not completed');
  return { status: result.status, filename: result.filename ?? file.name };
}
