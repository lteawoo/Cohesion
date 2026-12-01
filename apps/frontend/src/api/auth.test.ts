import { describe, expect, it, vi } from 'vitest';
import i18n from '@/i18n';
import { login } from './auth';
import { apiFetch } from './client';

vi.mock('./client', () => ({ apiFetch: vi.fn() }));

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
