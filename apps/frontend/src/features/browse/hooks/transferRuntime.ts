import type { ArchiveQueueEntry, UploadBatchQueueEntry } from './transferOperationsShared';

export class TransferRuntime {
  readonly session = new AbortController();
  readonly uploads = new Map<string, AbortController>();
  readonly downloads = new Map<string, AbortController>();
  readonly canceledUploads = new Set<string>();
  uploadQueue: UploadBatchQueueEntry[] = [];
  archiveQueue: ArchiveQueueEntry[] = [];
  activeUploads = 0;
  pendingPanelId?: string;
  activeArchives = 0;
  private hydrated = false;
  recoveringLegacy = false;
  checkingSessions = false;

  beginHydration(): boolean {
    if (this.hydrated) return false;
    this.hydrated = true;
    return true;
  }

  dispose() {
    this.pendingPanelId = undefined;
    this.session.abort();
    for (const controller of this.uploads.values()) controller.abort();
    for (const controller of this.downloads.values()) controller.abort();
    for (const batch of this.uploadQueue.splice(0)) batch.resolve(batch.settledResults);
    for (const task of this.archiveQueue.splice(0)) task.resolve();
  }
}
