import { apiFetch } from './client';
import { toAccountManagementError } from './accountManagementError';

export interface RoleItem {
  name: string;
  description: string;
  isSystem: boolean;
  permissions: string[];
}

export interface PermissionItem {
  key: string;
  description: string;
}

export async function listRoles(): Promise<RoleItem[]> {
  const response = await apiFetch('/api/roles');
  if (!response.ok) {
    throw await toAccountManagementError(response, 'accountSettings.loadRolesFailed');
  }
  return response.json();
}

export async function createRole(name: string, description: string): Promise<RoleItem> {
  const response = await apiFetch('/api/roles', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ name, description }),
  });
  if (!response.ok) {
    throw await toAccountManagementError(response, 'permissionSettings.roleCreateFailed');
  }
  return response.json();
}

export async function deleteRole(name: string): Promise<void> {
  const response = await apiFetch(`/api/roles/${encodeURIComponent(name)}`, { method: 'DELETE' });
  if (!response.ok) {
    throw await toAccountManagementError(response, 'permissionSettings.roleDeleteFailed');
  }
}

export async function listPermissionDefinitions(): Promise<PermissionItem[]> {
  const response = await apiFetch('/api/permissions');
  if (!response.ok) {
    throw await toAccountManagementError(response, 'permissionSettings.loadFailed');
  }
  return response.json();
}

export async function updateRolePermissions(roleName: string, permissions: string[]): Promise<void> {
  const response = await apiFetch(`/api/roles/${encodeURIComponent(roleName)}/permissions`, {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ permissions }),
  });
  if (!response.ok) {
    throw await toAccountManagementError(response, 'permissionSettings.savePermissionsFailed');
  }
}
