import { beforeEach, describe, expect, it, vi } from 'vitest';
import i18n from '@/i18n';
import { login } from './auth';
import { apiFetch } from './client';

vi.mock('./client', () => ({ apiFetch: vi.fn() }));

beforeEach(() => { vi.mocked(apiFetch).mockReset(); });

describe('login errors', () => {
  const credentials = { username: 'tester', password: 'wrong' };

  it.each([
    ['ko', '아이디 또는 비밀번호가 올바르지 않습니다.'],
    ['en', 'Incorrect username or password.'],
  ])('shows invalid credentials in %s and preserves other errors', async (language: string, expected: string) => {
    await i18n.changeLanguage(language);
    vi.mocked(apiFetch)
      .mockResolvedValueOnce(Response.json({ error: 'Invalid credentials' }, { status: 401 }))
      .mockResolvedValueOnce(Response.json({ error: 'Initial setup required' }, { status: 428 }));

    await expect(login(credentials)).rejects.toThrow(expected);
    await expect(login(credentials)).rejects.toThrow('Initial setup required');
  });
});

describe('session verification after login', () => {
  const credentials = { username: 'tester', password: 'correct' };
  const user = { id: 7, username: 'tester', nickname: 'Tester', role: 'user', permissions: [] };

  it('checks the session again after one unauthorized response', async () => {
    vi.mocked(apiFetch)
      .mockResolvedValueOnce(Response.json({ user }))
      .mockResolvedValueOnce(Response.json({ error: 'Unauthorized' }, { status: 401 }))
      .mockResolvedValueOnce(Response.json(user));

    await expect(login(credentials)).resolves.toEqual(user);
    expect(vi.mocked(apiFetch).mock.calls.slice(1)).toEqual([
      ['/api/auth/me', { cache: 'no-store' }, { skipAuthHandling: true }],
      ['/api/auth/me', { cache: 'no-store' }, { skipAuthHandling: true }],
    ]);
  });

  it('stops after two unauthorized responses', async () => {
    vi.mocked(apiFetch)
      .mockResolvedValueOnce(Response.json({ user }))
      .mockResolvedValueOnce(Response.json({ error: 'Unauthorized' }, { status: 401 }))
      .mockResolvedValueOnce(Response.json({ error: 'Unauthorized' }, { status: 401 }));

    await expect(login(credentials)).rejects.toMatchObject({ status: 401 });
    expect(apiFetch).toHaveBeenCalledTimes(3);
  });

  it('rejects an existing session for a different account', async () => {
    vi.mocked(apiFetch)
      .mockResolvedValueOnce(Response.json({ user }))
      .mockResolvedValueOnce(Response.json({ ...user, id: 12 }));

    await expect(login(credentials)).rejects.toMatchObject({ status: 401 });
    expect(apiFetch).toHaveBeenCalledTimes(2);
  });
});
