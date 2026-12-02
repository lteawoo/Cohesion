import { afterEach, describe, expect, it, vi } from 'vitest';
import i18n from '@/i18n';
import { createRole } from './roles';

describe('roles API errors', () => {
  afterEach(async () => {
    vi.restoreAllMocks();
    await i18n.changeLanguage('ko');
  });

  it.each(['error', 'message'])('reads the backend %s field', async (field: string) => {
    vi.spyOn(globalThis, 'fetch').mockResolvedValue(Response.json({ [field]: 'Role already exists' }, { status: 409 }));

    await expect(createRole('reviewer', '')).rejects.toMatchObject({ message: 'Role already exists', status: 409 });
  });

  it('uses the current language for known errors and the fallback', async () => {
    await i18n.changeLanguage('en');
    vi.spyOn(globalThis, 'fetch')
      .mockResolvedValueOnce(Response.json({ error: 'Failed to create Role' }, { status: 400 }))
      .mockResolvedValueOnce(Response.json({}, { status: 503 }));

    await expect(createRole('reviewer', '')).rejects.toMatchObject({ message: 'Failed to create role.', status: 400 });
    await expect(createRole('reviewer', '')).rejects.toMatchObject({ message: 'Failed to create role. (status: 503)', status: 503 });
  });
});
