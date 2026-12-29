import { App } from 'antd';
import { render } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, expect, it, vi } from 'vitest';
import { updateRolePermissions } from '@/api/roles';
import PermissionSettings from './PermissionSettings';

const session = vi.hoisted(() => ({ t: (key: string) => key, permissions: [] as string[], refresh: vi.fn() }));
vi.mock('@/features/auth/useAuth', () => ({
  useAuth: () => ({ user: { permissions: session.permissions, role: 'staff' }, refreshSession: session.refresh }),
}));
vi.mock('react-i18next', () => ({ useTranslation: () => ({ t: session.t }) }));
vi.mock('@/api/roles', () => ({
  listRoles: async () => [
    { name: 'admin', isSystem: true, permissions: ['account.read'] },
    { name: 'staff', isSystem: false, permissions: ['file.read'] },
  ],
  listPermissionDefinitions: async () => [
    { key: 'account.read', description: 'Read accounts' },
    { key: 'file.read', description: 'Read files' },
  ],
  updateRolePermissions: vi.fn(),
}));

beforeEach(() => {
  vi.clearAllMocks();
  session.permissions = ['account.read'];
});

it('shows grouped grants and optional codes without exposing write actions to readers', async () => {
  const user = userEvent.setup();
  const view = render(<App><PermissionSettings /></App>);
  const grant = await view.findByRole('checkbox', { name: 'Read accounts' }) as HTMLInputElement;
  expect(grant.checked && grant.disabled).toBe(true);
  expect(view.queryByText('file.read')).toBeNull();
  await user.click(view.getByText('settingsPage.admin.showCodes'));
  expect(view.getByText('file.read')).toBeTruthy();
  expect(view.queryByText('permissionSettings.savePermissionsButton')).toBeNull();
  expect(view.queryByText('permissionSettings.deleteRoleButton')).toBeNull();
});

it('protects system roles and preserves grants from other groups when saving the current role', async () => {
  session.permissions.push('account.write');
  const user = userEvent.setup();
  const view = render(<App><PermissionSettings /></App>);
  await view.findByText('Read accounts');
  expect(view.queryByText('permissionSettings.deleteRoleButton')).toBeNull();
  await user.click(view.getByRole('button', { name: /staff/ }));
  expect(view.getByText('permissionSettings.deleteRoleButton')).toBeTruthy();
  await user.click(view.getByText('Read accounts'));
  await user.click(view.getByText('permissionSettings.savePermissionsButton'));
  expect(updateRolePermissions).toHaveBeenCalledWith('staff', ['file.read', 'account.read']);
  expect(session.refresh).toHaveBeenCalledOnce();
});

it.each(['continue', 'discard'])('handles %s when switching roles with unsaved permissions', async (action: string) => {
  session.permissions.push('account.write');
  const user = userEvent.setup();
  const view = render(<App><PermissionSettings /></App>);
  const account = await view.findByRole('checkbox', { name: 'Read accounts' }) as HTMLInputElement;
  const files = view.getByRole('checkbox', { name: 'Read files' }) as HTMLInputElement;
  const save = view.getByRole('button', { name: /savePermissionsButton/ }) as HTMLButtonElement;
  expect(save.disabled).toBe(true);
  await user.click(files);
  expect(files.checked).toBe(true);
  expect(save.disabled).toBe(false);
  await user.click(view.getByRole('button', { name: /staff/ }));
  await user.click(await view.findByText('drafts.' + action));
  if (action === 'continue') {
    expect([account.checked, files.checked]).toEqual([true, true]);
    await user.click(files);
    expect(save.disabled).toBe(true);
    expect(updateRolePermissions).not.toHaveBeenCalled();
    return;
  }
  expect([account.checked, files.checked]).toEqual([false, true]);
  await user.click(view.getByRole('button', { name: /^admin/ }));
  expect([account.checked, files.checked]).toEqual([true, false]);
  expect(updateRolePermissions).not.toHaveBeenCalled();
});
