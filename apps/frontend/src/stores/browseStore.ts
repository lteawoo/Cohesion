import { create } from 'zustand';
import type { FileNode } from '@/features/browse/types';
import type { Space } from '@/features/space/types';
import { useSpaceStore } from './spaceStore';
import { RecentFolders } from './recentFolders';
import { applyListing, listingHeader, listingVersions } from './listingDelta';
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
  fetchSpaceContents: (spaceId: number, relativePath: string, mode?: boolean | 'changed') => Promise<void>;
  invalidateTree: (targets?: TreeInvalidationTarget[]) => void;
  requestOpenTrash: (spaceId: number) => void;
  clearTrashOpenRequest: () => void;
  clearContent: () => void;
}

const recent = new RecentFolders();

let activeListing: { url: string; background: boolean; controller: AbortController; result: Promise<void> } | undefined;

function cancelListing() {
  activeListing?.controller.abort();
  activeListing = undefined;
}

function requestListing(url: string, mode: boolean | 'changed', load: (signal: AbortSignal) => Promise<void>) {
  const background = mode === true;
  if (activeListing?.url === url && mode !== 'changed' && (background || !activeListing.background)) {
    return activeListing.result;
  }
  cancelListing();
  const controller = new AbortController();
  const result = load(controller.signal).finally(() => {
    if (activeListing?.controller === controller) activeListing = undefined;
  });
  activeListing = { url, background, controller, result };
  return result;
}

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
      cancelListing();
      const folder = useSpaceStore.getState().spaces.find(item => item.id === nextSpace?.id);
      const cached = folder && recent.get(folder, nextPath);
      return {
        content: cached ?? [],
        error: null,
        isLoading: nextSpace !== undefined && !cached,
        selectedPath: nextPath,
        selectedSpace: nextSpace,
      };
    });
  },

  reconcileSelectedSpace: (spaces: Space[]) => {
    recent.reconcile(spaces);
    set((state) => {
      if (!state.selectedSpace) {
        return {};
      }

      const nextSelectedSpace = spaces.find((space) => space.id === state.selectedSpace?.id);
      if (!nextSelectedSpace) {
        cancelListing();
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
    const url = `/api/browse?path=${encodeURIComponent(path)}`;
    return requestListing(url, false, async signal => {
      set({ isLoading: true, error: null });
      try {
        const response = await apiFetch(url, { signal });
        if (signal.aborted) return;
        if (!response.ok) {
          throw await toApiError(response, i18n.t('storeErrors.loadDirectoryFailed'));
        }
        const data: FileNode[] = await response.json();
        if (signal.aborted) return;
        set({ content: data, isLoading: false });
      } catch (e) {
        if (signal.aborted) return;
        set({
          error: normalizeBrowseError(e, {
            fallbackMessage: i18n.t('storeErrors.loadDirectoryFailed'),
            t: (key) => i18n.t(key),
          }),
          isLoading: false,
        });
      }
    });
  },

  fetchSpaceContents: async (spaceId: number, relativePath: string, mode = false) => {
    if (mode === 'changed') recent.clear();
    const current = get();
    if (current.selectedSpace?.id !== spaceId || current.selectedPath !== normalizeRelativePath(relativePath)) return;
    const folder = useSpaceStore.getState().spaces.find(item => item.id === spaceId);
    const restoring = folder && recent.get(folder, current.selectedPath) === current.content;
    const url = `/api/spaces/${spaceId}/browse?path=${encodeURIComponent(current.selectedPath)}`;
    return requestListing(url, mode, async signal => {
      if (mode !== true && !restoring) set({ isLoading: true, error: null });
      const local = folder && !folder.source_kind;
      const base = local && mode === true ? listingVersions.get(current.content) : undefined;
      try {
        const headers = local ? { [listingHeader]: base ?? 'start' } : undefined;
        const response = await apiFetch(url, { signal, headers });
        if (signal.aborted) return;
        if (!response.ok) {
          throw await toApiError(response, i18n.t('storeErrors.loadSpaceDirectoryFailed'));
        }
        const payload = await response.json();

        if (signal.aborted) return;
        const data = applyListing(current.content, base, payload);
        const token = response.headers?.get(listingHeader);
        if (local && token) listingVersions.set(data, token);
        const spaces = useSpaceStore.getState().spaces;
        if (!spaces.some((space) => space.id === spaceId)) {
          get().reconcileSelectedSpace(spaces);
          return;
        }

        if (folder && spaces.includes(folder)) recent.put(folder, current.selectedPath, data);
        set({
          error: null,
          content: data,
          isLoading: false,
        });
      } catch (e) {
        if (signal.aborted) return;
        listingVersions.delete(current.content);
        const remote = Boolean(current.selectedSpace?.source_kind);
        const clearListing = remote || (e instanceof ApiError && [401, 403, 404].includes(e.status));
        if (clearListing) recent.clear();
        set({
          ...(clearListing ? { content: [] } : {}),
          error: remote ? new Error(i18n.t(storageErrorKey(e, current.selectedSpace?.source_kind))) : normalizeBrowseError(e, {
            fallbackMessage: i18n.t('storeErrors.loadSpaceDirectoryFailed'),
            t: (key) => i18n.t(key),
          }),
          isLoading: false,
        });
      }
    });
  },

  invalidateTree: (targets?: TreeInvalidationTarget[]) => {
    recent.clear();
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
    cancelListing();
    recent.clear();
    set({ isLoading: false, error: null, content: [], selectedPath: '', selectedSpace: undefined, trashOpenRequest: null, treeInvalidationTargets: [] });
  },
}));
