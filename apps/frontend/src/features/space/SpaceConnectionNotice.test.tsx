import { act, render } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { App } from 'antd';
import { afterEach, expect, it, vi } from 'vitest';
import { apiFetch } from '@/api/client';
import { clearConnections, publishConnections, useConnectionStore, type Connection } from '@/stores/connectionStore';
import { SpaceConnectionNotice } from './SpaceConnectionNotice';

const session = vi.hoisted(() => ({ user: { role: 'admin' } }));
vi.mock('@/features/auth/useAuth', () => ({ useAuth: () => session }));
vi.mock('@/api/client', () => ({ apiFetch: vi.fn() }));
vi.mock('react-i18next', () => ({ useTranslation: () => ({ t: (key: string) => key }) }));

const space = { id: 1, space_name: 'mini' };
function publish(connection?: Connection, pending = useConnectionStore.getState().pending) {
  act(() => publishConnections([{ spaceId: 1, offline: !!connection, connection }], pending));
}
afterEach(() => {
  session.user.role = 'admin';
  vi.mocked(apiFetch).mockReset();
  act(clearConnections);
});

it('only shows administrator guidance to members and never fetches a path', async () => {
  session.user.role = 'user';
  publish('changed');
  const view = render(<App><SpaceConnectionNotice space={space} /><SpaceConnectionNotice space={space} banner /></App>);
  expect(view.getByRole('status').textContent).toContain('spaceConnection.contact');
  await userEvent.click(view.getByRole('button', { name: /mini/ }));
  expect(await view.findByRole('dialog')).toBeTruthy();
  expect(apiFetch).not.toHaveBeenCalled();
});

it('requires confirmation and ignores a stale poll until a post-scan report arrives', async () => {
  publish('changed');
  const stale = useConnectionStore.getState().pending;
  vi.mocked(apiFetch).mockResolvedValueOnce(Response.json({ path: '/disk/mini', token: 'current' }))
    .mockResolvedValueOnce(Response.json({ checking: true }, { status: 202 }));
  const view = render(<App><SpaceConnectionNotice space={space} /></App>);
  await userEvent.click(view.getByRole('button', { name: /mini/ }));
  expect(await view.findByText('/disk/mini')).toBeTruthy();
  expect(apiFetch).toHaveBeenCalledTimes(1);
  await userEvent.click(view.getByRole('button', { name: 'spaceConnection.reconnect' }));
  expect(apiFetch).toHaveBeenLastCalledWith('/api/library/connection?id=1',
    expect.objectContaining({ method: 'POST', body: '{"token":"current"}' }));
  publish('changed', stale);
  expect(view.getByRole('button', { name: /checking/ })).toBeTruthy();
  publish('checking');
  publish();
  expect(view.queryByRole('button', { name: /mini/ })).toBeNull();
});

it('only retries the scan for unreachable storage', async () => {
  publish('offline');
  vi.mocked(apiFetch).mockResolvedValueOnce(Response.json({ checking: true }));
  const view = render(<App><SpaceConnectionNotice space={space} banner /></App>);
  await userEvent.click(view.getByRole('button', { name: 'spaceConnection.retry' }));
  expect(apiFetch).toHaveBeenCalledWith('/api/library/connection?id=1',
    expect.objectContaining({ method: 'POST', body: '{"retry":true}' }));
  publish('offline');
  expect(view.getByRole('button', { name: 'spaceConnection.retry' })).toBeTruthy();
});
