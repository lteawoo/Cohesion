import { afterEach, describe, expect, it, vi } from 'vitest';
import i18n from '@/i18n';
import { listAccounts } from './accounts';

describe('accounts API errors', () => {
  afterEach(() => vi.restoreAllMocks());

  it.each(['error', 'message'])('reads the backend %s field', async (field: string) => {
    vi.spyOn(globalThis, 'fetch').mockResolvedValue(Response.json({ [field]: 'Account is locked' }, { status: 403 }));

    await expect(listAccounts()).rejects.toMatchObject({ message: 'Account is locked', status: 403 });
  });

  it('localizes known server errors and the fallback for a non-JSON response', async () => {
    await i18n.changeLanguage('ko');
    vi.spyOn(globalThis, 'fetch')
      .mockResolvedValueOnce(Response.json({ error: 'Failed to list users' }, { status: 500 }))
      .mockResolvedValueOnce(new Response('Bad gateway', { status: 502 }));

    await expect(listAccounts()).rejects.toThrow('계정 목록을 불러오지 못했습니다');
    await expect(listAccounts()).rejects.toMatchObject({ message: '계정 목록을 불러오지 못했습니다 (status: 502)', status: 502 });
  });
});
