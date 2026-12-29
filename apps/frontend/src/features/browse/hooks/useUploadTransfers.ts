import { useCallback } from 'react';
import { cancelSession, findUpload, RESUMABLE_UPLOAD_THRESHOLD, sendResumableUpload } from './resumableUpload';
import { apiUpload } from '@/api/client';
import { isActiveTransferStatus, useTransferCenterStore, waitForUploads } from '@/stores/transferCenterStore';
import {
  createTransferId,
  isAbortError,
  MAX_ACTIVE_UPLOAD_BATCHES,
  normalizeRelativePath,
  normalizeUploadSource,
  type TransferMessageApi,
  type Translate,
  type UploadBatchQueueEntry,
  type UploadConflictPolicy,
  type UploadExecutionResult,
  type UploadExecutionTask,
  type UploadResult,
  type UploadSource,
  type UploadSummary,
  type UploadResponsePayload,
} from './transferOperationsShared';

interface UseUploadTransfersParams {
  t: Translate;
  message: TransferMessageApi;
  refreshContents: () => Promise<void>;
  promptConflictPolicy: (fileName: string) => Promise<UploadConflictPolicy | null>;
  readErrorMessage: (response: Response, fallback: string) => Promise<string>;
  setUploadTransferStatus: (
    transferId: string,
    name: string,
    status: 'queued' | 'uploading' | 'completed' | 'failed' | 'canceled' | 'expired',
    options?: { loaded?: number; total?: number; message?: string }
  ) => void;
}

function revealPendingUpload(id: string) {
  const store = useTransferCenterStore.getState();
  if (store.runtime.pendingPanelId === id) store.setOpen(true);
}

interface UseUploadTransfersResult {
  handleFileUpload: (files: UploadSource, targetPath: string) => Promise<void>;
  cancelUploadTransfer: (transferId: string) => boolean;
  dismissUploadTransfer: (transferId: string) => void;
  retryUploadTransfer: (transferId: string, source?: File) => boolean;
}

export function useUploadTransfers({
  t,
  message,
  refreshContents,
  promptConflictPolicy,
  readErrorMessage,
  setUploadTransferStatus,
}: UseUploadTransfersParams): UseUploadTransfersResult {
  const runtime = useTransferCenterStore(state => state.runtime);

  const performUpload = useCallback(
    async (
      file: File,
      targetPath: string,
      transferId: string,
      signal: AbortSignal,
      conflictPolicy?: UploadConflictPolicy
    ): Promise<UploadResult> => {
      const item = findUpload(transferId);
      if (item?.resume && item.spaceId) {
        return sendResumableUpload(item, file, signal, (loaded) => {
          setUploadTransferStatus(transferId, file.name, 'uploading', { loaded, total: file.size });
        }, conflictPolicy);
      }
      if (!item?.spaceId) {
        throw new Error(t('fileOperations.selectedSpaceRequired'));
      }

      if (useTransferCenterStore.getState().uploadsPaused) await waitForUploads(signal);
      signal.throwIfAborted();
      const formData = new FormData();
      formData.append('path', normalizeRelativePath(targetPath));
      formData.append('size', String(file.size));
      if (conflictPolicy) {
        formData.append('conflictPolicy', conflictPolicy);
      }
      formData.append('file', file);

      const response = await apiUpload(`/api/spaces/${item.spaceId}/files/upload`, {
        method: 'POST',
        body: formData,
      }, {
        signal,
        onUploadProgress: (loaded, total) => {
          setUploadTransferStatus(transferId, file.name, 'uploading', { loaded, total });
        },
      });

      if (!response.ok) {
        const errorMessage = await readErrorMessage(response, t('fileOperations.uploadFailed'));
        const uploadError = new Error(errorMessage) as Error & { status?: number };
        uploadError.status = response.status;
        throw uploadError;
      }

      const result = (await response.json()) as UploadResponsePayload;
      const status = result.status === 'skipped' ? 'skipped' : 'uploaded';
      const filename = typeof result.filename === 'string' && result.filename.trim()
        ? result.filename
        : file.name;
      return { status, filename };
    },
    [readErrorMessage, setUploadTransferStatus, t]
  );

  const settleCancellation = useCallback(async (transferId: string, name: string, total: number) => {
    if (runtime.session.signal.aborted) return;
    const item = findUpload(transferId);
    try {
      const completed = item?.resume ? await cancelSession(item, runtime.session.signal) : undefined;
      setUploadTransferStatus(transferId, name, completed ? 'completed' : 'canceled', {
        total, loaded: completed ? total : 0,
        message: completed ? undefined : t('fileOperations.transferCanceled'),
      });
    } catch {
      setUploadTransferStatus(transferId, name, 'failed', { total, message: t('fileOperations.cancelSessionFailed') });
    }
  }, [runtime, setUploadTransferStatus, t]);

  const runUploadBatch = useCallback(async (batch: UploadBatchQueueEntry): Promise<UploadExecutionResult[]> => {
    let batchConflictPolicy: UploadConflictPolicy | null = null;
    const results: UploadExecutionResult[] = [...batch.settledResults];

    for (const task of batch.tasks) {
      if (runtime.session.signal.aborted) break;
      if (runtime.canceledUploads.delete(task.transferId)) {
        await settleCancellation(task.transferId, task.file.name, task.file.size);
        results.push({
          transferId: task.transferId,
          file: task.file,
          outcome: 'canceled',
          message: t('fileOperations.transferCanceled'),
        });
        continue;
      }

      const abortController = new AbortController();
      runtime.uploads.set(task.transferId, abortController);
      setUploadTransferStatus(task.transferId, task.file.name, 'uploading', { loaded: findUpload(task.transferId)?.loaded ?? 0, total: task.file.size });

      try {
        const result = await performUpload(
          task.file,
          batch.targetPath,
          task.transferId,
          abortController.signal,
          batchConflictPolicy ?? undefined
        );
        runtime.uploads.delete(task.transferId);
        setUploadTransferStatus(task.transferId, task.file.name, 'completed', {
          loaded: task.file.size,
          total: task.file.size,
          message: result.status === 'skipped' ? t('fileOperations.transferItemSkipped') : undefined,
        });
        results.push({
          transferId: task.transferId,
          file: task.file,
          outcome: result.status === 'skipped' ? 'skipped' : 'uploaded',
          filename: result.filename,
        });
        continue;
      } catch (error: unknown) {
        if (runtime.session.signal.aborted) break;
        const status = error && typeof error === 'object' && 'status' in error
          ? Number(error.status)
          : 0;
        const interrupted = error instanceof TypeError && findUpload(task.transferId)?.resume;
        const errorMessage = interrupted ? t('fileOperations.reselectUploadFile') : error && typeof error === 'object' && 'message' in error
          ? String(error.message)
          : t('fileOperations.uploadFailed');

        if (isAbortError(error)) {
          runtime.uploads.delete(task.transferId);
          await settleCancellation(task.transferId, task.file.name, task.file.size);
          results.push({
            transferId: task.transferId,
            file: task.file,
            outcome: 'canceled',
            message: t('fileOperations.transferCanceled'),
          });
          continue;
        }

        if (status === 409 && !batchConflictPolicy) {
          revealPendingUpload(task.transferId);
          const selectedPolicy = await promptConflictPolicy(task.file.name);
          if (!selectedPolicy) {
            runtime.uploads.delete(task.transferId);
            await settleCancellation(task.transferId, task.file.name, task.file.size);
            results.push({
              transferId: task.transferId,
              file: task.file,
              outcome: 'canceled',
              message: t('fileOperations.transferCanceled'),
            });
            continue;
          }
          batchConflictPolicy = selectedPolicy;

          try {
            const retried = await performUpload(
              task.file,
              batch.targetPath,
              task.transferId,
              abortController.signal,
              batchConflictPolicy
            );
            runtime.uploads.delete(task.transferId);
            setUploadTransferStatus(task.transferId, task.file.name, 'completed', {
              loaded: task.file.size,
              total: task.file.size,
              message: retried.status === 'skipped' ? t('fileOperations.transferItemSkipped') : undefined,
            });
            results.push({
              transferId: task.transferId,
              file: task.file,
              outcome: retried.status === 'skipped' ? 'skipped' : 'uploaded',
              filename: retried.filename,
            });
          } catch (retryError: unknown) {
            runtime.uploads.delete(task.transferId);
            if (isAbortError(retryError)) {
              await settleCancellation(task.transferId, task.file.name, task.file.size);
              results.push({ transferId: task.transferId, file: task.file, outcome: 'canceled' });
              continue;
            }
            const retryMessage = retryError && typeof retryError === 'object' && 'message' in retryError
              ? String(retryError.message)
              : t('fileOperations.uploadFailed');
            setUploadTransferStatus(task.transferId, task.file.name, 'failed', {
              loaded: 0,
              total: task.file.size,
              message: retryMessage,
            });
            results.push({
              transferId: task.transferId,
              file: task.file,
              outcome: 'failed',
              message: retryMessage,
            });
          }
          continue;
        }

        runtime.uploads.delete(task.transferId);
        const expired = status === 404 && Boolean(findUpload(task.transferId)?.resume?.sessionId);
        setUploadTransferStatus(task.transferId, task.file.name, expired ? 'expired' : 'failed', {
          loaded: 0,
          total: task.file.size,
          message: expired ? t('fileOperations.resumeSessionExpired') : errorMessage,
        });
        results.push({
          transferId: task.transferId,
          file: task.file,
          outcome: 'failed',
          message: errorMessage,
        });
      }
    }

    return results;
  }, [runtime, performUpload, promptConflictPolicy, setUploadTransferStatus, settleCancellation, t]);

  const pumpUploadQueue = useCallback(function pumpUploadQueue() {
    while (runtime.activeUploads < MAX_ACTIVE_UPLOAD_BATCHES && runtime.uploadQueue.length > 0) {
      const nextBatch = runtime.uploadQueue.shift();
      if (!nextBatch) {
        return;
      }

      runtime.activeUploads += 1;
      void runUploadBatch(nextBatch)
        .then((results) => {
          nextBatch.resolve(results);
        })
        .catch((error) => {
          nextBatch.reject(error);
        })
        .finally(() => {
          runtime.activeUploads = Math.max(0, runtime.activeUploads - 1);
          pumpUploadQueue();
        });
    }
  }, [runtime, runUploadBatch]);

  const enqueueUploadBatch = useCallback((tasks: UploadExecutionTask[], targetPath: string): Promise<UploadExecutionResult[]> => {
    return new Promise((resolve, reject) => {
      runtime.uploadQueue.push({
        tasks,
        targetPath,
        settledResults: [],
        resolve,
        reject,
      });
      pumpUploadQueue();
    });
  }, [runtime, pumpUploadQueue]);

  const handleFileUpload = useCallback(async (files: UploadSource, targetPath: string) => {
    const uploadFiles = normalizeUploadSource(files);
    if (uploadFiles.length === 0) {
      return;
    }

    const summary: UploadSummary = { uploaded: 0, skipped: 0, failed: 0 };
    const failedReasons: string[] = [];
    const uploadedNames: string[] = [];
    const skippedNames: string[] = [];
    const store = useTransferCenterStore.getState();
    if (store.runtime !== runtime || runtime.session.signal.aborted) return;
    const deferPanel = uploadFiles.length === 1 && !store.isOpen && !store.uploadsPaused &&
      !store.transfers.some(item => isActiveTransferStatus(item.status));
    const queuedTasks = uploadFiles.map((file) => {
      const transferId = createTransferId();
      if (deferPanel) runtime.pendingPanelId = transferId;
      setUploadTransferStatus(transferId, file.name, 'queued', { loaded: 0, total: file.size });
      const item = findUpload(transferId);
      if (item && file.size > RESUMABLE_UPLOAD_THRESHOLD) {
        useTransferCenterStore.getState().upsertTransfer({
          ...item, resume: { sessionId: '', lastModified: file.lastModified, targetPath: normalizeRelativePath(targetPath) },
        });
      }
      return {
        transferId,
        file,
      };
    });

    let executionResults: UploadExecutionResult[] = [];
    const id = queuedTasks[0].transferId;
    const timer = deferPanel ? window.setTimeout(() => revealPendingUpload(id), 1000) : undefined;
    try {
      executionResults = await enqueueUploadBatch(queuedTasks, targetPath);
      if (executionResults.some(result => result.outcome === 'failed')) revealPendingUpload(id);
    } catch (error) {
      revealPendingUpload(id);
      message.error(error instanceof Error ? error.message : t('fileOperations.uploadFailed'));
      return;
    } finally {
      window.clearTimeout(timer);
      if (runtime.pendingPanelId === id) runtime.pendingPanelId = undefined;
    }
    if (runtime.session.signal.aborted) return;
    const abortedByUser = executionResults.some((result) => result.outcome === 'canceled');

    for (const result of executionResults) {
      switch (result.outcome) {
        case 'uploaded':
          summary.uploaded += 1;
          uploadedNames.push(result.filename ?? result.file.name);
          break;
        case 'skipped':
          summary.skipped += 1;
          skippedNames.push(result.filename ?? result.file.name);
          break;
        case 'failed':
          summary.failed += 1;
          failedReasons.push(`${result.file.name}: ${result.message ?? t('fileOperations.uploadFailed')}`);
          break;
        case 'canceled':
          break;
        default:
          break;
      }
    }

    if (summary.uploaded > 0 || summary.skipped > 0) {
      await refreshContents();
    }

    if (uploadFiles.length === 1) {
      if (abortedByUser) {
        message.info(t('fileOperations.uploadStopped'));
        return;
      }
      if (summary.uploaded === 1) {
        message.success(t('fileOperations.uploadSingleSuccess', { name: uploadedNames[0] ?? uploadFiles[0].name }));
        return;
      }
      if (summary.skipped === 1) {
        message.warning(t('fileOperations.uploadSingleSkipped', { name: skippedNames[0] ?? uploadFiles[0].name }));
        return;
      }
      message.error(failedReasons[0] ?? t('fileOperations.uploadFailed'));
      return;
    }

    const summaryMessage = t('fileOperations.uploadSummary', {
      uploaded: summary.uploaded,
      skipped: summary.skipped,
      failed: summary.failed,
    });
    if (abortedByUser) {
      message.warning(`${summaryMessage} (${t('fileOperations.userAbortedSuffix')})`);
      return;
    }
    if (summary.failed > 0) {
      const firstFailure = failedReasons[0] ? ` - ${failedReasons[0]}` : '';
      message.warning(`${summaryMessage}${firstFailure}`);
      return;
    }
    message.success(summaryMessage);
  }, [runtime, enqueueUploadBatch, message, refreshContents, setUploadTransferStatus, t]);

  const retryUploadTransfer = useCallback((transferId: string, source?: File): boolean => {
    const item = findUpload(transferId);
    if (!item?.resume || item.status !== 'failed') return false;
    const resume = async (file?: File) => {
      if (runtime.session.signal.aborted || !file || findUpload(transferId)?.status !== 'failed') return;
      if (file.name !== item.name || file.size !== item.total || file.lastModified !== item.resume!.lastModified) {
        message.warning(t('fileOperations.resumeFileMismatch'));
        return;
      }
      setUploadTransferStatus(transferId, file.name, 'queued', { total: file.size });
      const [result] = await enqueueUploadBatch([{ transferId, file }], item.resume!.targetPath);
      if (result?.outcome === 'uploaded') await refreshContents();
    };
    if (source) void resume(source);
    else {
      const input = document.createElement('input');
      input.type = 'file';
      input.onchange = () => resume(input.files?.[0]);
      input.click();
    }
    return true;
  }, [runtime, enqueueUploadBatch, message, refreshContents, setUploadTransferStatus, t]);

  const cancelUploadTransfer = useCallback((transferId: string): boolean => {
    const activeUploadController = runtime.uploads.get(transferId);
    if (activeUploadController) {
      activeUploadController.abort();
      return true;
    }

    const paused = findUpload(transferId);
    if (paused?.resume && paused.status === 'failed') {
      void settleCancellation(transferId, paused.name, paused.total);
      return true;
    }

    const queuedUploadBatch = runtime.uploadQueue.find((batch) => (
      batch.tasks.some((task) => task.transferId === transferId)
    ));
    if (queuedUploadBatch) {
      const queuedTaskIndex = queuedUploadBatch.tasks.findIndex((task) => task.transferId === transferId);
      const [queuedTask] = queuedUploadBatch.tasks.splice(queuedTaskIndex, 1);
      if (queuedTask) {
        queuedUploadBatch.settledResults.push({
          transferId: queuedTask.transferId,
          file: queuedTask.file,
          outcome: 'canceled',
          message: t('fileOperations.transferCanceled'),
        });
        void settleCancellation(queuedTask.transferId, queuedTask.file.name, queuedTask.file.size);
      }
      if (queuedUploadBatch.tasks.length === 0) {
        runtime.uploadQueue = runtime.uploadQueue.filter((batch) => batch !== queuedUploadBatch);
        queuedUploadBatch.resolve([...queuedUploadBatch.settledResults]);
      }
      return true;
    }

    const queuedUploadTransfer = useTransferCenterStore.getState().transfers.find((transfer) => (
      transfer.id === transferId && transfer.kind === 'upload' && transfer.status === 'queued'
    ));
    if (queuedUploadTransfer?.kind === 'upload') {
      runtime.canceledUploads.add(transferId);
      void settleCancellation(transferId, queuedUploadTransfer.name, queuedUploadTransfer.total);
      return true;
    }

    return false;
  }, [runtime, settleCancellation, t]);

  const dismissUploadTransfer = useCallback((transferId: string) => {
    runtime.uploads.delete(transferId);
    runtime.canceledUploads.delete(transferId);
  }, [runtime]);

  return {
    handleFileUpload,
    cancelUploadTransfer,
    dismissUploadTransfer,
    retryUploadTransfer,
  };
}
