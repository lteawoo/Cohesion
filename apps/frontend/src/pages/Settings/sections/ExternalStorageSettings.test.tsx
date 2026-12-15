import { render, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, expect, it, vi } from 'vitest';
import { externalStorageAPI } from '@/features/externalStorage/api';
import ExternalStorageSettings from './ExternalStorageSettings';

vi.mock('@/api/client', () => ({ apiFetch: vi.fn() }));
vi.mock('react-i18next', () => ({ useTranslation: () => ({ t: (key: string) => key }) }));
vi.mock('@/features/externalStorage/api', async importOriginal => ({
  ...await importOriginal<typeof import('@/features/externalStorage/api')>(),
  externalStorageAPI: {
    googleSetup: async () => ({ status: 'required' }),
    connections: vi.fn(), folders: vi.fn(), pause: vi.fn(),
  },
}));

beforeEach(() => {
  vi.clearAllMocks();
  vi.mocked(externalStorageAPI.connections).mockResolvedValue([]);
});

it('offers both connection types when empty and requires a successful SMB test before saving', async () => {
  const user = userEvent.setup();
  const view = render(<ExternalStorageSettings />);
  await view.findByText('externalStorage.empty');
  expect(view.getByRole('button', { name: 'externalStorage.googleConnection' })).toBeTruthy();
  await user.click(view.getByRole('button', { name: 'externalStorage.smbConnection' }));
  const dialog = within(await view.findByRole('dialog'));
  expect(dialog.getByRole('button', { name: 'externalStorage.save' }).hasAttribute('disabled')).toBe(true);
});

it('keeps test feedback on the tested connection and prevents testing a paused share', async () => {
  const connection = {
    id: 1, name: 'Team', host: 'nas', share: 'work', kind: 'smb' as const, username: 'reader',
    domain: '', lastSuccess: 0, spaces: ['Team files'], paused: false,
  };
  vi.mocked(externalStorageAPI.connections).mockResolvedValue([
    connection, { ...connection, id: 2, name: 'Archive', paused: true },
  ]);
  const view = render(<ExternalStorageSettings />);
  const [team, archive] = (await view.findAllByRole('article')).map(row => within(row));
  const user = userEvent.setup();
  await user.click(team.getByRole('button', { name: 'externalStorage.connectionTest' }));
  expect(externalStorageAPI.folders).toHaveBeenCalledWith(1, '');
  expect(await team.findByRole('status')).toBeTruthy();
  expect(archive.queryByRole('status')).toBeNull();
  expect(archive.getByRole('button', { name: 'externalStorage.connectionTest' }).hasAttribute('disabled')).toBe(true);
  await user.click(archive.getByRole('button', { name: 'externalStorage.resume' }));
  expect(externalStorageAPI.pause).toHaveBeenCalledWith(2, false);
});
