import { apiFetch } from '@/api/client';
import { toApiError } from '@/api/error';

export type StorageKind = 'smb';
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

async function storageRequest<T>(endpoint: string, method = 'GET', data?: object): Promise<T> {
  const response = await apiFetch('/api/external-storage/' + endpoint, {
    method,
    ...(data ? { headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(data) } : {}),
  });
  if (!response.ok) throw await toApiError(response, 'storage_operation_failed');
  if (response.status === 204) return undefined as T;
  return response.json();
}

export const externalStorageAPI = {
  connections: () => storageRequest<StorageConnection[]>('connections'),
  addSMB: (config: SMBConfig) => storageRequest<{ id: number }>('connections', 'POST', config),
  testSMB: (config: SMBConfig, path: string) =>
    storageRequest<StorageFolder[]>('test?' + new URLSearchParams({ path }), 'POST', config),
  folders: (id: number, path: string) =>
    storageRequest<StorageFolder[]>('connections/' + id + '/folders?' + new URLSearchParams({ path })),
  pause: (id: number, paused: boolean) => storageRequest<void>('connections/' + id, 'PATCH', { paused }),
  changePassword: (id: number, password: string) => storageRequest<void>('connections/' + id, 'PATCH', { password }),
  addSpace: (data: { name: string; root: string; connectionId?: number; config?: SMBConfig }) =>
    storageRequest<{ id: number }>('spaces', 'POST', data),
};

export function storageErrorKey(error: unknown): string {
  if (error instanceof Error && /^(storage_(unavailable|authentication_failed|paused|permission_denied|item_not_found)|invalid_storage_selection|space_name_in_use)$/.test(error.message)) {
    return 'externalStorage.' + error.message;
  }
  return 'externalStorage.storage_operation_failed';
}
