import i18n from '@/i18n';
import { toApiError } from './error';

const errorKeys = new Map([
  ['Unauthorized', 'apiErrors.authUnauthorized'],
  ['Forbidden', 'apiErrors.accountManagementForbidden'],
  ['Invalid request body', 'apiErrors.invalidRequestBody'],
  ['Failed to list users', 'accountSettings.loadAccountsFailed'],
  ['Failed to create user', 'accountSettings.createFailed'],
  ['Failed to update user', 'accountSettings.editFailed'],
  ['Failed to delete user', 'accountSettings.deleteFailed'],
  ['Failed to get permissions', 'accountSettings.loadSpacePermissionsFailed'],
  ['Failed to update permissions', 'accountSettings.saveSpacePermissionsFailed'],
  ['Failed to list roles', 'accountSettings.loadRolesFailed'],
  ['Failed to list permissions', 'permissionSettings.loadFailed'],
  ['Failed to create Role', 'permissionSettings.roleCreateFailed'],
  ['Failed to delete Role', 'permissionSettings.roleDeleteFailed'],
  ['Failed to update Role permissions', 'permissionSettings.savePermissionsFailed'],
]);

export async function toAccountManagementError(response: Response, fallbackKey: string): Promise<Error> {
  const error = await toApiError(response, i18n.t(fallbackKey));
  const key = errorKeys.get(error.message);
  if (key) error.message = i18n.t(key);
  return error;
}
