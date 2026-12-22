import { apiFetch } from '@/api/client';
import { forgetUpload, savedUploads } from '@/stores/uploadRestart';
import i18n from '@/i18n';
import { useTransferCenterStore, type ArchiveTransferItem } from '@/stores/transferCenterStore';
import type { TransferRuntime } from './transferRuntime';

// v0.9.2 stored transfer rows without an account. Only the server can confirm
// which pending upload sessions and archive jobs belong to the signed-in user.
export async function recoverLegacyTransfers(runtime: TransferRuntime, resumeArchive: (item: ArchiveTransferItem) => void) {
  const { ownerId, pendingLegacy } = useTransferCenterStore.getState();
  if (!ownerId || runtime.recoveringLegacy || runtime.session.signal.aborted) return;
  runtime.recoveringLegacy = true;
  try {
    const known = new Set([...useTransferCenterStore.getState().transfers, ...pendingLegacy].map(item => item.id));
    const restored = savedUploads(ownerId).filter(item => !known.has(item.id));
    for (const item of [...pendingLegacy, ...restored]) {
      if (runtime.session.signal.aborted) break;
      if (!item.spaceId) continue;
      const upload = item.kind === 'upload' && item.resume;
      const jobId = item.kind === 'archive' && item.jobId;
      const resource = upload ? `upload-sessions?id=${encodeURIComponent(upload.sessionId)}`
        : jobId ? `archive-downloads?jobId=${encodeURIComponent(jobId)}` : null;
      if (!resource) continue;
      try {
        const response = await apiFetch(`/api/spaces/${item.spaceId}/files/${resource}`, { signal: runtime.session.signal });
        if (runtime.session.signal.aborted) break;
        if (response.status === 404 && !known.has(item.id)) forgetUpload(ownerId, item.id);
        if (!response.ok) continue;
        const data = await response.json();
        if (runtime.session.signal.aborted) break;
        const store = useTransferCenterStore.getState();
        if (store.ownerId !== ownerId || store.transfers.some(row => row.id === item.id)) continue;
        if (item.kind === 'upload' && upload && data.id === upload.sessionId) {
          if (data.status === 'active' && Number.isSafeInteger(data.offset) && data.offset >= 0 && data.offset <= item.total) {
            store.upsertTransfer({
              ...item, loaded: data.offset, status: 'failed',
              progressPercent: item.total > 0 ? Math.round(100 * data.offset / item.total) : 0,
              message: i18n.t('fileOperations.reselectUploadFile'),
            });
          } else if (data.status === 'uploaded' || data.status === 'skipped') {
            store.upsertTransfer({ ...item, status: 'completed', loaded: item.total, progressPercent: 100, resume: undefined });
          } else continue;
        } else if (item.kind === 'archive' && jobId && data.jobId === jobId) {
          if (['queued', 'running', 'ready'].includes(data.status)) resumeArchive({ ...item, status: data.status });
          else if (['expired', 'failed', 'canceled'].includes(data.status)) store.upsertTransfer({ ...item, status: data.status });
          else continue;
        } else continue;
        if (known.has(item.id)) {
          useTransferCenterStore.setState(state => ({ pendingLegacy: state.pendingLegacy.filter(pending => pending.id !== item.id) }));
        }
      } catch {
        // A disconnected tab can retry on its next online event or explorer mount.
      }
    }
  } finally {
    runtime.recoveringLegacy = false;
  }
}
