import { create } from 'zustand';
import { shallow } from 'zustand/shallow';
import type { Space, SpaceRootValidationResult } from '@/features/space/types';
import { apiFetch } from '@/api/client';
import { toApiError } from '@/api/error';
import i18n from '@/i18n';

interface SpaceStore {
  spaces: Space[];
  selectedSpace: Space | undefined;
  isLoading: boolean;
  error: Error | null;

  fetchSpaces: () => Promise<void>;
  clearSpaces: () => void;
  setSelectedSpace: (space: Space | undefined) => void;
  createSpace: (name: string, path: string) => Promise<void>;
  validateSpaceRoot: (path: string) => Promise<SpaceRootValidationResult>;
  renameSpace: (id: number, name: string) => Promise<void>;
  deleteSpace: (id: number) => Promise<void>;
}

function normalizeUnknownError(error: unknown, fallbackMessage: string): Error {
  if (error instanceof Error) {
    return error;
  }
  return new Error(fallbackMessage);
}

function reconcileSelectedSpace(spaces: Space[], selectedSpace: Space | undefined): Space | undefined {
  if (!selectedSpace) {
    return undefined;
  }
  return spaces.find((space) => space.id === selectedSpace.id);
}

let latestListRequest = 0;

export const useSpaceStore = create<SpaceStore>((set, get) => ({
  spaces: [],
  selectedSpace: undefined,
  isLoading: false,
  error: null,

  clearSpaces: () => {
    latestListRequest++;
    set({ spaces: [], selectedSpace: undefined, isLoading: false, error: null });
  },

  fetchSpaces: async () => {
    const request = ++latestListRequest;
    set({ isLoading: true, error: null });
    try {
      const response = await apiFetch('/api/spaces');
      if (!response.ok) {
        if (request === latestListRequest && (response.status === 401 || response.status === 403)) {
          set({ spaces: [], selectedSpace: undefined });
        }
        throw await toApiError(response, i18n.t('storeErrors.loadSpaceListFailed'));
      }
      const data: Space[] = await response.json();
      if (request !== latestListRequest) return;
      set((state) => {
        // Keep the expanded tree and current folder when a background refresh finds no changes.
        const unchanged = data.length === state.spaces.length && data.every((space, i) => shallow(space, state.spaces[i]));
        const spaces = unchanged ? state.spaces : data;
        return { spaces, selectedSpace: reconcileSelectedSpace(spaces, state.selectedSpace), isLoading: false };
      });
    } catch (e) {
      if (request !== latestListRequest) return;
      set({ error: normalizeUnknownError(e, i18n.t('storeErrors.loadSpaceListFailed')), isLoading: false });
    }
  },

  setSelectedSpace: (space: Space | undefined) => {
    set({ selectedSpace: space });
  },

  createSpace: async (name: string, path: string) => {
    set({ isLoading: true, error: null });
    try {
      const response = await apiFetch('/api/spaces', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          space_name: name,
          space_path: path,
        }),
      });

      if (!response.ok) {
        throw await toApiError(response, i18n.t('storeErrors.createSpaceFailed'));
      }

      await get().fetchSpaces();
    } catch (e) {
      const error = normalizeUnknownError(e, i18n.t('storeErrors.createSpaceFailed'));
      set({ error, isLoading: false });
      throw error;
    }
  },

  validateSpaceRoot: async (path: string) => {
    const response = await apiFetch('/api/spaces/validate-root', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        space_path: path,
      }),
    });

    if (!response.ok) {
      throw await toApiError(response, i18n.t('directorySetup.validationFailed'));
    }

    return await response.json() as SpaceRootValidationResult;
  },

  renameSpace: async (id: number, name: string) => {
    set({ isLoading: true, error: null });
    try {
      const response = await apiFetch(`/api/spaces/${id}`, {
        method: 'PATCH',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          space_name: name.trim(),
        }),
      });

      if (!response.ok) {
        throw await toApiError(response, i18n.t('storeErrors.renameSpaceFailed'));
      }

      await get().fetchSpaces();
    } catch (e) {
      const error = normalizeUnknownError(e, i18n.t('storeErrors.renameSpaceFailed'));
      set({ error, isLoading: false });
      throw error;
    }
  },

  deleteSpace: async (id: number) => {
    set({ isLoading: true, error: null });
    try {
      const response = await apiFetch(`/api/spaces/${id}`, {
        method: 'DELETE',
      });

      if (!response.ok) {
        throw await toApiError(response, i18n.t('storeErrors.deleteSpaceFailed'));
      }

      await get().fetchSpaces();
    } catch (e) {
      const error = normalizeUnknownError(e, i18n.t('storeErrors.deleteSpaceFailed'));
      set({ error, isLoading: false });
      throw error;
    }
  },
}));
