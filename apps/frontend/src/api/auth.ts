import { apiFetch } from './client';
import { ApiError } from './error';
import i18n from '@/i18n';

export interface AuthUser {
  id: number;
  username: string;
  nickname: string;
  role: string;
  permissions: string[];
}

export interface LoginRequest {
  username: string;
  password: string;
}

export interface UpdateProfileRequest {
  nickname?: string;
  currentPassword?: string;
  newPassword?: string;
}

function parseErrorMessage(data: unknown, fallback: string): string {
  if (!data || typeof data !== 'object') {
    return fallback;
  }
  const maybeError = (data as { error?: unknown }).error;
  if (typeof maybeError === 'string' && maybeError.trim().length > 0) {
    return maybeError;
  }
  const maybeMessage = (data as { message?: unknown }).message;
  if (typeof maybeMessage === 'string' && maybeMessage.trim().length > 0) {
    return maybeMessage;
  }
  return fallback;
}

async function readErrorMessage(response: Response, fallback: string): Promise<string> {
  let body: unknown;
  try {
    body = await response.json();
  } catch {
    body = null;
  }
  return parseErrorMessage(body, fallback);
}

export async function login(payload: LoginRequest): Promise<AuthUser> {
  const response = await apiFetch('/api/auth/login', {
    method: 'POST',
    headers: {
      'Content-Type': 'application/json',
    },
    body: JSON.stringify(payload),
  });

  if (!response.ok) {
    const message = await readErrorMessage(response, i18n.t('apiErrors.authLoginFailed'));
    if (response.status === 401 && message === 'Invalid credentials') {
      throw new Error(i18n.t('apiErrors.invalidCredentials'));
    }
    throw new Error(message);
  }

  const { user } = await response.json() as { user: AuthUser };
  const options = { skipAuthHandling: true };
  const currentUser = await me(options).catch((error: unknown) => {
    if (error instanceof ApiError && error.status === 401) return me(options);
    throw error;
  });
  if (currentUser.id !== user.id) {
    throw new ApiError(i18n.t('apiErrors.authUnauthorized'), { status: 401 });
  }
  return currentUser;
}

export async function me(options?: { skipAuthHandling: boolean }): Promise<AuthUser> {
  const response = await apiFetch('/api/auth/me', { cache: 'no-store' }, options);
  if (!response.ok) {
    const message = await readErrorMessage(response, i18n.t('apiErrors.authUnauthorized'));
    throw new ApiError(message, { status: response.status });
  }
  return response.json();
}

export async function refreshAuth(): Promise<AuthUser> {
  const response = await apiFetch('/api/auth/refresh', {
    method: 'POST',
  });
  if (!response.ok) {
    throw new Error(await readErrorMessage(response, i18n.t('apiErrors.authRefreshFailed')));
  }
  const data = await response.json() as { user: AuthUser };
  return data.user;
}

export async function logout(): Promise<void> {
  const response = await apiFetch('/api/auth/logout', {
    method: 'POST',
  });
  if (!response.ok) {
    throw new Error(await readErrorMessage(response, i18n.t('apiErrors.authLogoutFailed')));
  }
}

export async function updateProfile(payload: UpdateProfileRequest): Promise<AuthUser> {
  const response = await apiFetch('/api/auth/me', {
    method: 'PATCH',
    headers: {
      'Content-Type': 'application/json',
    },
    body: JSON.stringify(payload),
  });

  if (!response.ok) {
    throw new Error(await readErrorMessage(response, i18n.t('apiErrors.authProfileUpdateFailed')));
  }

  return response.json();
}
