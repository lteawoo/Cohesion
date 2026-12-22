import type { UploadTransferItem } from './transferCenterStore';

const prefix = (owner: number) => `cohesion-upload-v1:${owner}:`;
const lifetime = 24 * 60 * 60 * 1000;

export function forgetUpload(owner: number | null, id?: string) {
  if (!owner) return;
  try {
    if (id) localStorage.removeItem(prefix(owner) + id);
    else for (const key of Object.keys(localStorage)) {
      if (key.startsWith(prefix(owner))) localStorage.removeItem(key);
    }
  } catch {
    // Browser storage can be disabled independently of this tab's session.
  }
}

export function rememberUpload(owner: number | null, item: UploadTransferItem) {
  if (!owner) return;
  const { id, name, spaceId, total, resume, updatedAt, status } = item;
  if (!resume?.sessionId || !['uploading', 'queued', 'failed'].includes(status)) {
    forgetUpload(owner, id);
    return;
  }
  const { sessionId, targetPath, lastModified } = resume;
  try {
    localStorage.setItem(prefix(owner) + id, JSON.stringify({
      id, name, spaceId, total, updatedAt, sessionId, targetPath, lastModified,
    }));
  } catch {
    // A quota error must not interrupt an active upload.
  }
}

export function savedUploads(owner: number): UploadTransferItem[] {
  const result: UploadTransferItem[] = [];
  try {
    for (const key of Object.keys(localStorage)) {
      if (!key.startsWith(prefix(owner))) continue;
      try {
        const { id, name, total, spaceId, updatedAt, sessionId, targetPath, lastModified } = JSON.parse(localStorage.getItem(key) ?? 'null');
        if (typeof id !== 'string' || !id || key !== prefix(owner) + id || typeof name !== 'string'
          || !Number.isSafeInteger(total) || total <= 0 || !Number.isSafeInteger(spaceId) || spaceId <= 0
          || !Number.isFinite(updatedAt) || Date.now() - updatedAt >= lifetime
          || typeof sessionId !== 'string' || !sessionId || typeof targetPath !== 'string' || !Number.isFinite(lastModified)) {
          localStorage.removeItem(key);
          continue;
        }
        result.push({ id, name, total, spaceId, updatedAt, kind: 'upload', status: 'failed',
          resume: { sessionId, targetPath, lastModified }, loaded: 0, progressPercent: 0 });
      } catch {
        localStorage.removeItem(key);
      }
    }
  } catch {
    // Continue with sessionStorage if the browser denies persistent storage.
  }
  return result;
}
