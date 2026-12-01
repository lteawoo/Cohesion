import { toApiError } from '@/api/error';
import i18n from '@/i18n';

function localizeFileOperationError(status: number, message: string): string {
  if (status === 403) {
    switch (message) {
      case 'Forbidden':
        return i18n.t('fileOperations.permissionDenied');
      case 'Permission denied':
        return i18n.t('fileOperations.storagePermissionDenied');
      case 'Access denied: insufficient destination space permission':
        return i18n.t('fileOperations.destinationPermissionDenied');
    }
  }
  return message;
}

export async function readFileOperationError(response: Response, fallback: string): Promise<string> {
  const data = await response.json().catch(() => null);
  const message = [data?.message, data?.error].find((value): value is string => typeof value === 'string' && value.length > 0);
  return localizeFileOperationError(response.status, message ?? fallback);
}

export async function toFileOperationError(response: Response, fallback: string): Promise<Error> {
  const error = await toApiError(response, fallback);
  error.message = localizeFileOperationError(response.status, error.message);
  return error;
}
