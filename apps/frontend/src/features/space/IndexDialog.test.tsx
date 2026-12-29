import { render } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { App } from 'antd';
import { expect, it, vi } from 'vitest';
import { apiFetch } from '@/api/client';
import { IndexDialog } from './IndexDialog';

vi.mock('@/features/auth/useAuth', () => ({ useAuth: () => ({ user: { role: 'admin', permissions: ['server.config.write'] } }) }));
vi.mock('@/api/client', () => ({ apiFetch: vi.fn() }));
vi.mock('react-i18next', () => ({ useTranslation: () => ({ t: (key: string) => key, i18n: { language: 'ko' } }) }));

const policy = { enabled: true, thumbnails: true, priority: 0, version: 2, folders: ['private'], extensions: [], paused: false };
const detail = { policy, files: 1, folders: 0, ready: 0, checked: 0, history: [], checking: false };
it('stages exclusions until save and keeps the draft if another admin has updated the rules', async () => {
  vi.mocked(apiFetch).mockResolvedValueOnce(Response.json(detail)).mockResolvedValueOnce(new Response(null, { status: 409 }));
  const close = vi.fn();
  const user = userEvent.setup();
  const view = render(<App><IndexDialog target={{ id: 1, name: 'mini', folder: 'media/tmp' }} onClose={close} /></App>);
  expect(await view.findByText('media/tmp')).toBeTruthy();
  expect(apiFetch).toHaveBeenCalledTimes(1);
  await user.click(view.getByRole('switch', { name: 'indexing.paused' }));
  await user.click(view.getByRole('button', { name: 'indexing.save' }));
  expect(await view.findByText('indexing.stale')).toBeTruthy();
  expect(close).not.toHaveBeenCalled();
  const saved = JSON.parse(String(vi.mocked(apiFetch).mock.calls[1][1]?.body));
  expect(saved).toEqual({ ...policy, folders: ['private', 'media/tmp'], paused: true });
  await user.click(view.getByText('indexing.close'));
  await user.click(await view.findByText('drafts.continue'));
  expect(close).not.toHaveBeenCalled();
  expect(view.getByText('media/tmp')).toBeTruthy();
  expect(apiFetch).toHaveBeenCalledTimes(2);
});

it('returns focus to the dialog when reloading discards a conflicting edit', async () => {
  vi.mocked(apiFetch).mockResolvedValueOnce(Response.json(detail))
    .mockResolvedValueOnce(new Response(null, { status: 409 }))
    .mockResolvedValueOnce(Response.json(detail));
  const user = userEvent.setup();
  const view = render(<App><IndexDialog target={{ id: 1, name: 'mini', settings: true }} onClose={vi.fn()} /></App>);
  await user.click(await view.findByRole('switch', { name: 'indexing.paused' }));
  await user.click(view.getByText('indexing.save'));
  await user.click(await view.findByText('processing.reload'));
  await user.click(await view.findByText('drafts.discard'));
  await vi.waitFor(() => expect(view.getByText('indexing.close').closest('button')).toBe(document.activeElement));
  expect(view.queryByText('drafts.pending')).toBeNull();
});

it('keeps the requested history tab and shows paused status separately from settings', async () => {
  vi.mocked(apiFetch).mockResolvedValueOnce(Response.json({ ...detail, policy: { ...policy, paused: true } }));
  const view = render(<App><IndexDialog target={{ id: 1, name: 'mini' }} onClose={vi.fn()} /></App>);
  expect(await view.findByText('indexing.pausedStatus')).toBeTruthy();
  expect(view.getByRole('tab', { name: 'indexing.history' }).getAttribute('aria-selected')).toBe('true');
  expect((view.getByRole('button', { name: 'indexing.rescan' }) as HTMLButtonElement).disabled).toBe(true);
  await userEvent.click(view.getByRole('tab', { name: 'indexing.settings' }));
  expect(await view.findByText('indexing.settingsHint')).toBeTruthy();
});
