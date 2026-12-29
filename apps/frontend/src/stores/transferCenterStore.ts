import { create } from 'zustand';
import { forgetUpload, rememberUpload } from './uploadRestart';
import { TransferRuntime } from '@/features/browse/hooks/transferRuntime';
import { createJSONStorage, persist } from 'zustand/middleware';
import type { StateStorage } from 'zustand/middleware';

export type BrowserTransferStatus =
  | 'uploading'
  | 'queued'
  | 'running'
  | 'ready'
  | 'completed'
  | 'handed_off'
  | 'failed'
  | 'expired'
  | 'canceled';

type BrowserTransferKind = 'upload' | 'archive' | 'download';
interface BaseTransferItem {
  id: string;
  kind: BrowserTransferKind;
  name: string;
  status: BrowserTransferStatus;
  message?: string;
  updatedAt: number;
  spaceId?: number;
}

interface UploadResumeInfo {
  sessionId: string;
  targetPath: string;
  lastModified: number;
}

export interface UploadTransferItem extends BaseTransferItem {
  resume?: UploadResumeInfo;
  kind: 'upload';
  loaded: number;
  total: number;
  progressPercent: number;
}

export interface ArchiveTransferItem extends BaseTransferItem {
  kind: 'archive';
  jobId?: string;
  requestedPaths?: string[];
  processedItems: number;
  totalItems: number;
  processedSourceBytes: number;
  totalSourceBytes: number;
}

export interface DownloadTransferItem extends BaseTransferItem {
  kind: 'download';
  loaded?: number;
  total?: number;
}

export type BrowserTransferItem = UploadTransferItem | ArchiveTransferItem | DownloadTransferItem;
type UploadTransferInsert = Omit<UploadTransferItem, 'updatedAt'> & { updatedAt?: number };
type ArchiveTransferInsert = Omit<
  ArchiveTransferItem,
  'updatedAt' | 'processedItems' | 'totalItems' | 'processedSourceBytes' | 'totalSourceBytes'
> & {
  updatedAt?: number;
  processedItems?: number;
  totalItems?: number;
  processedSourceBytes?: number;
  totalSourceBytes?: number;
};
type DownloadTransferInsert = Omit<DownloadTransferItem, 'updatedAt'> & { updatedAt?: number };
type TransferInsert =
  | UploadTransferInsert
  | ArchiveTransferInsert
  | DownloadTransferInsert;

const ACTIVE_TRANSFER_STATUSES: BrowserTransferStatus[] = ['uploading', 'queued', 'running'];
const CLEARABLE_TRANSFER_STATUSES: BrowserTransferStatus[] = ['completed', 'handed_off'];
const TERMINAL_HISTORY_LIMIT = 24;
const TRANSFER_CENTER_STORAGE_KEY = 'cohesion-transfer-center-v1';

const noopStorage: StateStorage = {
  getItem: () => null,
  setItem: () => undefined,
  removeItem: () => undefined,
};

function readStoredTransfers(value: unknown): BrowserTransferItem[] {
  if (!Array.isArray(value)) return [];
  return value.filter((item): item is BrowserTransferItem => {
    if (!item || typeof item.id !== 'string' || typeof item.name !== 'string' || !Number.isFinite(item.updatedAt)
      || !['uploading', 'queued', 'running', 'ready', 'completed', 'handed_off', 'failed', 'expired', 'canceled'].includes(item.status)
      || (item.message != null && typeof item.message !== 'string')) return false;
    switch (item.kind) {
      case 'upload':
        return Number.isFinite(item.total) && item.total >= 0 && Number.isFinite(item.loaded)
          && (!item.resume || (Number.isSafeInteger(item.spaceId) && typeof item.resume.sessionId === 'string'
            && typeof item.resume.targetPath === 'string' && Number.isFinite(item.resume.lastModified)));
      case 'archive':
        return (item.jobId == null || typeof item.jobId === 'string')
          && (item.requestedPaths == null || (Array.isArray(item.requestedPaths)
            && item.requestedPaths.every((path: unknown) => typeof path === 'string')));
      case 'download':
        return true;
      default:
        return false;
    }
  });
}

function isActiveStatus(status: BrowserTransferStatus): boolean {
  return ACTIVE_TRANSFER_STATUSES.includes(status);
}

function isClearableStatus(status: BrowserTransferStatus): boolean {
  return CLEARABLE_TRANSFER_STATUSES.includes(status);
}

function orderTransfers(transfers: BrowserTransferItem[]): BrowserTransferItem[] {
  return [...transfers].sort((left, right) => {
    const leftGroup = isActiveStatus(left.status) ? 0 : 1;
    const rightGroup = isActiveStatus(right.status) ? 0 : 1;
    if (leftGroup !== rightGroup) {
      return leftGroup - rightGroup;
    }
    return right.updatedAt - left.updatedAt;
  });
}

function applyTerminalRetention(transfers: BrowserTransferItem[]): BrowserTransferItem[] {
  let history = 0;
  let retries = 0;
  return orderTransfers(transfers).filter(item => {
    if (isActiveStatus(item.status) || item.status === 'ready') return true;
    if (item.kind === 'upload' && item.status === 'failed' && item.resume?.sessionId) return true;
    if (item.kind === 'archive' && item.spaceId && item.requestedPaths?.length
      && (item.status === 'failed' || item.status === 'expired' || item.status === 'canceled')) {
      return ++retries <= TERMINAL_HISTORY_LIMIT;
    }
    return ++history <= TERMINAL_HISTORY_LIMIT;
  });
}

function toBrowserTransferItem(transfer: TransferInsert): BrowserTransferItem {
  const updatedAt = transfer.updatedAt ?? Date.now();
  if (transfer.kind === 'archive') {
    return {
      ...transfer,
      updatedAt,
      processedItems: transfer.processedItems ?? 0,
      totalItems: transfer.totalItems ?? 0,
      processedSourceBytes: transfer.processedSourceBytes ?? 0,
      totalSourceBytes: transfer.totalSourceBytes ?? 0,
    };
  }

  return {
    ...transfer,
    updatedAt,
  };
}

interface TransferCenterStore {
  uploadsPaused: boolean;
  setUploadsPaused: (paused: boolean) => void;
  ownerId: number | null;
  pendingLegacy: BrowserTransferItem[];
  runtime: TransferRuntime;
  isOpen: boolean;
  transfers: BrowserTransferItem[];
  upsertTransfer: (transfer: TransferInsert) => void;
  dismissTransfer: (transferId: string) => void;
  clearCompletedTransfers: () => void;
  setOpen: (open: boolean) => void;
  toggleOpen: () => void;
  reset: () => void;
}

type PersistedTransferCenterState = Pick<TransferCenterStore, 'transfers' | 'ownerId' | 'pendingLegacy'>;

export function isActiveTransferStatus(status: BrowserTransferStatus): boolean {
  return isActiveStatus(status);
}

export function isClearableTransferStatus(status: BrowserTransferStatus): boolean {
  return isClearableStatus(status);
}

const transferStorage = createJSONStorage<PersistedTransferCenterState>(() => (
  typeof window === 'undefined' ? noopStorage : window.sessionStorage
));

export const useTransferCenterStore = create<TransferCenterStore>()(
  persist(
    (set, get) => ({
      uploadsPaused: false,
      setUploadsPaused: uploadsPaused => set({ uploadsPaused }),
      ownerId: null,
      pendingLegacy: [],
      runtime: new TransferRuntime(),
      isOpen: false,
      transfers: [],

      upsertTransfer: (transfer) => {
        set((state) => {
          const nextTransfer = toBrowserTransferItem(transfer);
          if (nextTransfer.kind === 'upload') rememberUpload(state.ownerId, nextTransfer);
          const transferIndex = state.transfers.findIndex((item) => item.id === transfer.id);
          const nextTransfers = transferIndex === -1
            ? [nextTransfer, ...state.transfers]
            : state.transfers.map((item, index) => (index === transferIndex ? nextTransfer : item));

          return {
            uploadsPaused: state.uploadsPaused && nextTransfers.some(item => item.kind === 'upload' && isActiveStatus(item.status)),
            isOpen: state.isOpen || (transferIndex === -1 && state.runtime.pendingPanelId !== transfer.id),
            transfers: applyTerminalRetention(nextTransfers),
          };
        });
      },

      dismissTransfer: (transferId) => {
        if (get().runtime.pendingPanelId === transferId) get().runtime.pendingPanelId = undefined;
        forgetUpload(get().ownerId, transferId);
        set((state) => {
          const nextTransfers = state.transfers.filter((transfer) => transfer.id !== transferId);
          return {
            transfers: nextTransfers,
          };
        });
      },

      clearCompletedTransfers: () => {
        set((state) => {
          const nextTransfers = state.transfers.filter((transfer) => !isClearableStatus(transfer.status));
          return {
            transfers: nextTransfers,
          };
        });
      },

      setOpen: (open) => {
        get().runtime.pendingPanelId = undefined;
        set({ isOpen: open });
      },

      toggleOpen: () => {
        get().setOpen(!get().isOpen);
      },

      reset: () => {
        forgetUpload(get().ownerId);
        get().runtime.dispose();
        set({ isOpen: false, uploadsPaused: false, transfers: [], runtime: new TransferRuntime() });
      },
    }),
    {
      name: TRANSFER_CENTER_STORAGE_KEY,
      storage: transferStorage,
      partialize: (state) => ({
        ownerId: state.ownerId,
        pendingLegacy: state.pendingLegacy,
        transfers: state.transfers,
      }),
      merge: (persistedState, currentState) => {
        const saved = persistedState as PersistedTransferCenterState | undefined;
        const ownerId = typeof saved?.ownerId === 'number' && Number.isSafeInteger(saved.ownerId) && saved.ownerId > 0
          ? saved.ownerId : null;
        const transfers = readStoredTransfers(saved?.transfers);
        const pending = saved && typeof saved === 'object' && !Object.hasOwn(saved, 'ownerId') ? transfers : readStoredTransfers(saved?.pendingLegacy);
        const pendingLegacy = pending.filter(item =>
          (item.kind === 'upload' && item.resume?.sessionId && ['uploading', 'queued', 'failed'].includes(item.status))
          || (item.kind === 'archive' && item.jobId && ['queued', 'running', 'ready'].includes(item.status))
        );
        const retained = ownerId == null ? [] : applyTerminalRetention(transfers);
        const state = { ownerId, pendingLegacy, transfers: retained };
        if (ownerId != null && retained.length < transfers.length) {
          // Zustand does not persist the result of a same-version merge until the next update.
          transferStorage?.setItem(TRANSFER_CENTER_STORAGE_KEY, { state, version: 0 });
        }
        return { ...currentState, ...state };
      },
    }
  )
);

export function waitForUploads(signal: AbortSignal) {
  signal.throwIfAborted();
  return new Promise<void>((resolve, reject) => {
    const finish = () => {
      unsubscribe();
      signal.removeEventListener('abort', finish);
      if (signal.aborted) reject(signal.reason);
      else resolve();
    };
    const unsubscribe = useTransferCenterStore.subscribe(state => {
      if (!state.uploadsPaused) finish();
    });
    signal.addEventListener('abort', finish);
    if (!useTransferCenterStore.getState().uploadsPaused) finish();
  });
}

export function suspendTransferAccount() {
  useTransferCenterStore.getState().runtime.dispose();
  useTransferCenterStore.setState({ isOpen: false, uploadsPaused: false });
}

export function setTransferAccount(ownerId: number | null) {
  const state = useTransferCenterStore.getState();
  if (state.ownerId !== ownerId) forgetUpload(state.ownerId);
  if (state.ownerId === ownerId) {
    if (state.runtime.session.signal.aborted) useTransferCenterStore.setState({ runtime: new TransferRuntime() });
    return;
  }
  state.runtime.dispose();
  useTransferCenterStore.setState({ ownerId, isOpen: false, uploadsPaused: false, transfers: [], runtime: new TransferRuntime() });
}
