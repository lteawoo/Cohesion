import { render } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, expect, it, vi } from 'vitest';
import GoogleDriveSetupGate from './GoogleDriveSetupGate';

const api = vi.hoisted(() => ({
  googleSetup: vi.fn(),
  saveGoogleSetup: vi.fn(),
}));

vi.mock('./api', async importOriginal => ({
  ...await importOriginal<typeof import('./api')>(),
  externalStorageAPI: api,
}));
vi.mock('react-i18next', async importOriginal => ({
  ...await importOriginal<typeof import('react-i18next')>(),
  useTranslation: () => ({ t: (key: string) => key }),
}));

beforeEach(() => vi.resetAllMocks());

it('leads from a rejected callback to a saved setup and then the connection screen', async () => {
  const user = userEvent.setup();
  api.googleSetup.mockResolvedValue({ status: 'required' });
  api.saveGoogleSetup
    .mockRejectedValueOnce(new Error('invalid_google_oauth_callback'))
    .mockResolvedValueOnce({ status: 'saved' });
  const configured = vi.fn();
  const view = render(<GoogleDriveSetupGate onClose={vi.fn()} onConfigured={configured}>
    <button>Connect account</button>
  </GoogleDriveSetupGate>);
  const upload = await view.findByLabelText('externalStorage.googleOAuthFile');
  const client = { web: { client_id: 'sample-client', client_secret: 'sample-secret' } };
  const file = new File([JSON.stringify(client)], 'web.json', { type: 'application/json' });
  Object.defineProperty(file, 'text', { value: () => Promise.resolve(JSON.stringify(client)) });
  await user.upload(upload, file);
  const save = view.getByRole('button', { name: 'externalStorage.googleSetupContinue' });
  await user.click(save);
  expect(await view.findByText('externalStorage.invalid_google_oauth_callback')).toBeTruthy();
  expect(view.queryByRole('button', { name: 'Connect account' })).toBeNull();
  const callback = view.getByLabelText('externalStorage.googleCallbackURL');
  await user.clear(callback);
  await user.type(callback, 'https://drive.example/api/external-storage/google/callback');
  await user.click(save);
  expect(await view.findByRole('button', { name: 'Connect account' })).toBeTruthy();
  expect(api.saveGoogleSetup).toHaveBeenLastCalledWith(client, 'https://drive.example/api/external-storage/google/callback');
  expect(configured).toHaveBeenCalledWith({ status: 'saved' });
});

it('opens the connection screen directly for a server-managed setup', async () => {
  api.googleSetup.mockResolvedValue({ status: 'server_managed' });
  const view = render(<GoogleDriveSetupGate onClose={vi.fn()}><button>Connect account</button></GoogleDriveSetupGate>);
  expect(await view.findByRole('button', { name: 'Connect account' })).toBeTruthy();
  expect(view.queryByLabelText('externalStorage.googleOAuthFile')).toBeNull();
  expect(api.saveGoogleSetup).not.toHaveBeenCalled();
});
