import { apiFetch } from '@/api/client';
import { toApiError } from '@/api/error';

export type StorageKind = 'smb' | 'google_drive';
export type SMBConfig = { name: string; host: string; share: string; username: string; domain: string; password: string };
export type StorageConnection = Omit<SMBConfig, 'password'> & {
  id: number;
  kind: StorageKind;
  paused: boolean;
  lastSuccess: number;
  spaces: string[];
};
export type StorageFolder = { name: string; path: string; isDir: boolean };

export const emptySMBConfig: SMBConfig = { name: '', host: '', share: '', username: '', domain: '', password: '' };

async function storageRequest<T>(endpoint: string, method = 'GET', data?: object, signal?: AbortSignal): Promise<T> {
  const response = await apiFetch('/api/external-storage/' + endpoint, {
    method,
    signal,
    ...(data ? { headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(data) } : {}),
  });
  if (!response.ok) throw await toApiError(response, 'storage_operation_failed');
  if (response.status === 204) return undefined as T;
  return response.json();
}

export type GoogleDriveSetup = {
  status: 'required' | 'saved' | 'server_managed';
  callbackUrl?: string;
};

export const externalStorageAPI = {
  googleSetup: () => storageRequest<GoogleDriveSetup>('google/configuration'),
  saveGoogleSetup: (webClient: unknown, callbackUrl: string) =>
    storageRequest<GoogleDriveSetup>('google/configuration', 'POST', { webClient, callbackUrl }),
  startGoogle: (data: { name?: string; connectionId?: number }) =>
    storageRequest<{ state: string; url: string }>('google/start', 'POST', data),
  cancelGoogle: (state: string) => storageRequest<void>('google/cancel', 'POST', { state }),
  googleStatus: (state: string, signal: AbortSignal) =>
    storageRequest<{ ready: boolean }>('google/status?' + new URLSearchParams({ state }), 'GET', undefined, signal),
  googleFolders: (state: string, path: string) => storageRequest<StorageFolder[]>('google/folders', 'POST', { state, path }),
  addGoogle: (state: string) => storageRequest<{ id: number }>('google/connections', 'POST', { state }),
  connections: () => storageRequest<StorageConnection[]>('connections'),
  addSMB: (config: SMBConfig) => storageRequest<{ id: number }>('connections', 'POST', config),
  testSMB: (config: SMBConfig, path: string) =>
    storageRequest<StorageFolder[]>('test?' + new URLSearchParams({ path }), 'POST', config),
  folders: (id: number, path: string) =>
    storageRequest<StorageFolder[]>('connections/' + id + '/folders?' + new URLSearchParams({ path })),
  pause: (id: number, paused: boolean) => storageRequest<void>('connections/' + id, 'PATCH', { paused }),
  changePassword: (id: number, password: string) => storageRequest<void>('connections/' + id, 'PATCH', { password }),
  addSpace: (data: { name: string; root: string; kind?: StorageKind; connectionId?: number; config?: SMBConfig; googleState?: string }) =>
    storageRequest<{ id: number }>('spaces', 'POST', data),
};

export function storageErrorKey(error: unknown, kind?: StorageKind): string {
  if (kind === 'google_drive' && error instanceof Error && error.message === 'storage_authentication_failed') {
    return 'externalStorage.googleAuthentication';
  }
  if (error instanceof Error) {
    switch (error.message) {
      case 'storage_oauth_canceled': return 'externalStorage.googleAuthorizationCanceled';
      case 'storage_oauth_completed': return 'externalStorage.googleAuthorizationCompleted';
      case 'storage_oauth_cancel_unconfirmed': return 'externalStorage.googleAuthorizationCancelUnconfirmed';
    }
  }
  if (error instanceof Error && /^(storage_(unavailable|authentication_failed|paused|permission_denied|item_not_found|oauth_pending|popup_blocked)|invalid_storage_selection|space_name_in_use|invalid_google_oauth_file|invalid_google_oauth_callback|google_oauth_already_configured)$/.test(error.message)) {
    return 'externalStorage.' + error.message;
  }
  return 'externalStorage.storage_operation_failed';
}
