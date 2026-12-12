import { useEffect } from 'react';
import { useTransferCenterStore } from '@/stores/transferCenterStore';
import type {
  ArchiveTransferItem,
  BrowserTransferItem,
  DownloadTransferItem,
  UploadTransferItem,
} from '@/stores/transferCenterStore';
import { checkUploadSessions } from './resumableUpload';
import { recoverLegacyTransfers } from './recoverLegacyTransfers';
import type { Translate } from './transferOperationsShared';

interface UseTransferHydrationParams {
  t: Translate;
  upsertTransfer: (transfer: BrowserTransferItem) => void;
  resumeArchiveTransfer: (transfer: ArchiveTransferItem, notify: boolean) => void;
}

export function useTransferHydration({
  t,
  upsertTransfer,
  resumeArchiveTransfer,
}: UseTransferHydrationParams): void {
  const runtime = useTransferCenterStore(state => state.runtime);

  useEffect(() => {
    const check = () => { void checkUploadSessions(runtime); };
    const legacy = () => { void recoverLegacyTransfers(runtime, item => resumeArchiveTransfer(item, false)); };
    const recover = () => {
      legacy();
      check();
    };
    legacy();
    const timer = window.setInterval(check, 60 * 60 * 1000);
    window.addEventListener('online', recover);
    return () => {
      window.clearInterval(timer);
      window.removeEventListener('online', recover);
    };
  }, [runtime, resumeArchiveTransfer]);

  useEffect(() => {
    if (runtime.session.signal.aborted || !runtime.beginHydration()) {
      return;
    }
    const persistedTransfers = useTransferCenterStore.getState().transfers;
    persistedTransfers.forEach((transfer) => {
      if (
        transfer.kind === 'upload'
        && (transfer.status === 'queued' || transfer.status === 'uploading')
      ) {
        const uploadTransfer = transfer as UploadTransferItem;
        upsertTransfer({
          ...uploadTransfer,
          status: 'failed',
          message: t(uploadTransfer.resume ? 'fileOperations.reselectUploadFile' : 'fileOperations.transferInterruptedOnReload'),
        });
        return;
      }

      if (transfer.kind === 'download' && transfer.status === 'running') {
        const downloadTransfer = transfer as DownloadTransferItem;
        upsertTransfer({
          ...downloadTransfer,
          status: 'failed',
          message: t('fileOperations.transferInterruptedOnReload'),
        });
        return;
      }

      if (
        transfer.kind === 'archive'
        && (transfer.status === 'queued' || transfer.status === 'running' || transfer.status === 'ready')
      ) {
        const archiveTransfer = transfer as ArchiveTransferItem;
        if (!archiveTransfer.jobId || !archiveTransfer.spaceId) {
          upsertTransfer({
            ...archiveTransfer,
            status: 'failed',
            message: t('fileOperations.transferInterruptedOnReload'),
          });
          return;
        }

        resumeArchiveTransfer(archiveTransfer, false);
      }
    });
    void checkUploadSessions(runtime);
  }, [runtime, resumeArchiveTransfer, t, upsertTransfer]);
}
