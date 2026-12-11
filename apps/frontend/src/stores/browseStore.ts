import { create } from 'zustand';
import type { FileNode } from '@/features/browse/types';
import type { Space } from '@/features/space/types';
import { useSpaceStore } from './spaceStore';
import { apiFetch } from '@/api/client';
import { ApiError, toApiError } from '@/api/error';
import i18n from '@/i18n';
import { storageErrorKey } from '@/features/externalStorage/api';
import { normalizeBrowseError } from '@/features/browse/browseError';

function normalizeRelativePath(path: string): string {
  return path.replace(/^\/+/, '').replace(/\/+$/, '');
}

export interface TreeInvalidationTarget {
  path: string;
  spaceId?: number;
}

interface TrashOpenRequest {
  spaceId: number;
  nonce: number;
}

interface BrowseStore {
  selectedPath: string;
  selectedSpace: Space | undefined;
  content: FileNode[];
  isLoading: boolean;
  error: Error | null;
  treeRefreshVersion: number;
  treeInvalidationTargets: TreeInvalidationTarget[];
  trashOpenRequest: TrashOpenRequest | null;

  setPath: (path: string, space?: Space) => void;
  reconcileSelectedSpace: (spaces: Space[]) => void;
  fetchSystemContents: (path: string) => Promise<void>;
  fetchSpaceContents: (spaceId: number, relativePath: string, background?: boolean) => Promise<void>;
  invalidateTree: (targets?: TreeInvalidationTarget[]) => void;
  requestOpenTrash: (spaceId: number) => void;
  clearTrashOpenRequest: () => void;
  clearContent: () => void;
}

let latestDirectoryRequest = 0;

export const useBrowseStore = create<BrowseStore>((set, get) => ({
  selectedPath: '',
  selectedSpace: undefined,
  content: [],
  isLoading: false,
  error: null,
  treeRefreshVersion: 0,
  treeInvalidationTargets: [],
  trashOpenRequest: null,

  setPath: (path: string, space?: Space) => {
    set((state) => {
      const nextSpace = space !== undefined ? space : state.selectedSpace;
      const nextPath = nextSpace ? normalizeRelativePath(path) : path;
      if (nextSpace?.id === state.selectedSpace?.id && nextPath === state.selectedPath) return {};
      latestDirectoryRequest++;
      return {
        content: [],
        error: null,
        isLoading: nextSpace !== undefined,
        selectedPath: nextPath,
        selectedSpace: nextSpace,
      };
    });
  },

  reconcileSelectedSpace: (spaces: Space[]) => {
    set((state) => {
      if (!state.selectedSpace) {
        return {};
      }

      const nextSelectedSpace = spaces.find((space) => space.id === state.selectedSpace?.id);
      if (!nextSelectedSpace) {
        latestDirectoryRequest++;
        return {
          isLoading: false,
          content: [],
          error: null,
          selectedPath: '',
          selectedSpace: undefined,
          trashOpenRequest: null,
        };
      }
      if (nextSelectedSpace === state.selectedSpace) {
        return {};
      }

      return {
        selectedSpace: nextSelectedSpace,
      };
    });
  },

  // Space 등록 모달 전용 — 시스템 디렉터리 탐색에서만 사용
  fetchSystemContents: async (path: string) => {
    if (get().selectedSpace) return;
    const request = ++latestDirectoryRequest;
    set({ isLoading: true, error: null });
    try {
      const url = `/api/browse?path=${encodeURIComponent(path)}`;
      const response = await apiFetch(url);
      if (!response.ok) {
        throw await toApiError(response, i18n.t('storeErrors.loadDirectoryFailed'));
      }
      const data: FileNode[] = await response.json();
      if (request !== latestDirectoryRequest) return;
      set({ content: data, isLoading: false });
    } catch (e) {
      if (request !== latestDirectoryRequest) return;
      set({
        error: normalizeBrowseError(e, {
          fallbackMessage: i18n.t('storeErrors.loadDirectoryFailed'),
          t: (key) => i18n.t(key),
        }),
        isLoading: false,
      });
    }
  },

  fetchSpaceContents: async (spaceId: number, relativePath: string, background = false) => {
    const current = get();
    if (current.selectedSpace?.id !== spaceId || current.selectedPath !== normalizeRelativePath(relativePath)) return;
    const request = ++latestDirectoryRequest;
    if (!background) set({ isLoading: true, error: null });
    try {
      const url = `/api/spaces/${spaceId}/browse?path=${encodeURIComponent(relativePath)}`;
      const response = await apiFetch(url);
      if (!response.ok) {
        throw await toApiError(response, i18n.t('storeErrors.loadSpaceDirectoryFailed'));
      }
      const data: FileNode[] = await response.json();

      if (request !== latestDirectoryRequest) return;
      const spaces = useSpaceStore.getState().spaces;
      if (!spaces.some((space) => space.id === spaceId)) {
        get().reconcileSelectedSpace(spaces);
        return;
      }

      set({
        error: null,
        content: data,
        isLoading: false,
      });
    } catch (e) {
      if (request !== latestDirectoryRequest) return;
      const remote = Boolean(current.selectedSpace?.source_kind);
      const clearListing = remote || (e instanceof ApiError && [401, 403, 404].includes(e.status));
      set({
        ...(clearListing ? { content: [] } : {}),
        error: remote ? new Error(i18n.t(storageErrorKey(e, current.selectedSpace?.source_kind))) : normalizeBrowseError(e, {
          fallbackMessage: i18n.t('storeErrors.loadSpaceDirectoryFailed'),
          t: (key) => i18n.t(key),
        }),
        isLoading: false,
      });
    }
  },

  invalidateTree: (targets?: TreeInvalidationTarget[]) => {
    const normalizedTargets = (targets ?? [])
      .filter((target) => target.path)
      .map((target) => ({
        path: target.path,
        spaceId: target.spaceId,
      }));

    const dedupedTargets = Array.from(
      new Map(normalizedTargets.map((target) => [`${target.spaceId ?? 'none'}::${target.path}`, target])).values()
    );

    set((state) => ({
      treeRefreshVersion: state.treeRefreshVersion + 1,
      treeInvalidationTargets: dedupedTargets,
    }));
  },

  requestOpenTrash: (spaceId: number) => {
    set((state) => ({
      trashOpenRequest: {
        spaceId,
        nonce: (state.trashOpenRequest?.nonce ?? 0) + 1,
      },
    }));
  },

  clearTrashOpenRequest: () => {
    set({ trashOpenRequest: null });
  },

  clearContent: () => {
    latestDirectoryRequest++;
    set({ isLoading: false, error: null, content: [], selectedPath: '', selectedSpace: undefined, trashOpenRequest: null, treeInvalidationTargets: [] });
  },
}));
