import { render } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import type { ChangeEvent, ReactNode } from 'react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import AccountSettings from './AccountSettings';
import {
  listAccountPermissions,
  listAccounts,
  listSpaces,
  updateAccountPermissions,
} from '@/api/accounts';
import { listRoles } from '@/api/roles';

const h = vi.hoisted(() => {
  const messageApi = {
    success: vi.fn(),
    error: vi.fn(),
  };
  const t = (key: string, options?: Record<string, unknown>) => {
    if (options?.username) {
      return `${key}:${String(options.username)}`;
    }
    if (options?.id) {
      return `${key}:${String(options.id)}`;
    }
    return key;
  };

  return {
    permissions: ['account.write'],
    messageApi,
    t,
  };
});

vi.mock('@/features/auth/useAuth', () => ({
  useAuth: () => ({ user: { permissions: h.permissions } }),
}));

vi.mock('react-i18next', () => ({
  useTranslation: () => ({
    t: h.t,
  }),
}));

vi.mock('@ant-design/icons', () => ({
  DeleteOutlined: () => null,
  EditOutlined: () => null,
  PlusOutlined: () => null,
  ReloadOutlined: () => null,
  UserOutlined: () => null,
}));

vi.mock('antd', () => {
  const App = Object.assign(
    ({ children }: { children: ReactNode }) => <div>{children}</div>,
    {
      useApp: () => ({
        message: h.messageApi,
      }),
    }
  );

  return {
    App,
    Button: ({
      children,
      onClick,
      disabled,
      type,
    }: {
      children: ReactNode;
      onClick?: () => void;
      disabled?: boolean;
      type?: 'button' | 'submit' | 'reset';
    }) => (
      <button type={type ?? 'button'} onClick={onClick} disabled={disabled}>
        {children}
      </button>
    ),
    Card: ({ children }: { children: ReactNode }) => <section>{children}</section>,
    Grid: {
      useBreakpoint: () => ({ lg: true }),
    },
    Input: ({
      value,
      onChange,
    }: {
      value?: string;
      onChange?: (event: ChangeEvent<HTMLInputElement>) => void;
    }) => <input value={value} onChange={onChange} />,
    Modal: ({
      open,
      title,
      children,
      onOk,
      okText,
      onCancel,
      cancelText,
    }: {
      open: boolean;
      title?: ReactNode;
      children: ReactNode;
      onOk?: () => void;
      okText?: ReactNode;
      onCancel?: () => void;
      cancelText?: ReactNode;
    }) => open ? (
      <div>
        {title ? <h2>{title}</h2> : null}
        {children}
        <button type="button" onClick={onOk}>{okText ?? 'ok'}</button>
        <button type="button" onClick={onCancel}>{cancelText ?? 'cancel'}</button>
      </div>
    ) : null,
    Popconfirm: ({ children }: { children: ReactNode }) => <>{children}</>,
    Select: ({
      disabled,
      value,
      onChange,
      options,
    }: {
      disabled?: boolean;
      value?: string | number;
      onChange?: (value: string | number) => void;
      options?: Array<{ value: string | number; label: ReactNode }>;
    }) => (
      <select
        disabled={disabled}
        value={value ?? ''}
        onChange={(event) => onChange?.(event.target.value)}
      >
        {options?.map((item) => (
          <option key={String(item.value)} value={String(item.value)}>
            {item.label}
          </option>
        ))}
      </select>
    ),
    Space: ({ children }: { children: ReactNode }) => <div>{children}</div>,
    Table: ({
      columns,
      dataSource,
      rowKey,
    }: {
      columns: Array<{ key?: string; dataIndex?: string; render?: (_: unknown, item: Record<string, unknown>) => ReactNode }>;
      dataSource: Array<Record<string, unknown>>;
      rowKey: string | ((item: Record<string, unknown>) => string | number);
    }) => (
      <table>
        <tbody>
          {dataSource.map((item) => (
            <tr key={typeof rowKey === 'function' ? rowKey(item) : String(item[rowKey])}>
              {columns.map((column, index) => (
                <td key={column.key ?? index}>
                  {column.render?.(column.dataIndex ? item[column.dataIndex] : undefined, item)
                    ?? (column.dataIndex ? item[column.dataIndex] as ReactNode : null)}
                </td>
              ))}
            </tr>
          ))}
        </tbody>
      </table>
    ),
    Tag: ({ children }: { children: ReactNode }) => <span>{children}</span>,
    Typography: {
      Text: ({ children }: { children: ReactNode }) => <span>{children}</span>,
    },
  };
});

vi.mock('@/api/accounts', () => ({
  listAccounts: vi.fn(),
  createAccount: vi.fn(),
  deleteAccount: vi.fn(),
  updateAccount: vi.fn(),
  listAccountPermissions: vi.fn(),
  updateAccountPermissions: vi.fn(),
  listSpaces: vi.fn(),
}));

vi.mock('@/api/roles', () => ({
  listRoles: vi.fn(),
}));

vi.mock('../components/SettingSectionHeader', () => ({
  default: ({ title, subtitle }: { title: ReactNode; subtitle: ReactNode }) => (
    <header>
      <h1>{title}</h1>
      <p>{subtitle}</p>
    </header>
  ),
}));

const accountUser = {
  id: 7,
  username: 'member',
  nickname: 'Member',
  role: 'user',
  createdAt: '2026-03-07T00:00:00Z',
  updatedAt: '2026-03-07T00:00:00Z',
};

const spaceItem = {
  id: 3,
  space_name: 'Alpha',
};

describe('AccountSettings', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    h.permissions = ['account.write', 'space.read'];
    vi.mocked(listAccounts).mockResolvedValue([accountUser]);
    vi.mocked(listRoles).mockResolvedValue([
      { name: 'admin', description: 'admin', isSystem: true, permissions: [] },
      { name: 'user', description: 'user', isSystem: true, permissions: [] },
    ]);
    vi.mocked(listSpaces).mockResolvedValue([spaceItem]);
    vi.mocked(listAccountPermissions).mockResolvedValue([
      { userId: accountUser.id, spaceId: spaceItem.id, permission: 'manage' },
    ]);
    vi.mocked(updateAccountPermissions).mockResolvedValue();
  });

  it('disables account mutations for a read-only role', async () => {
    h.permissions = ['account.read'];
    const view = render(<AccountSettings />);
    const add = await view.findByRole('button', { name: 'accountSettings.addAccount' });
    expect((add as HTMLButtonElement).disabled).toBe(true);
  });

  it('shows existing space grants without requesting the space list for an account-only viewer', async () => {
    h.permissions = ['account.read'];
    const user = userEvent.setup();
    const view = render(<AccountSettings />);

    await view.findByText('member');
    expect(listSpaces).not.toHaveBeenCalled();
    await user.click(view.getByRole('button', { name: 'accountSettings.spacePermissionsButton' }));

    expect(await view.findByText('accountSettings.spaceId:3')).toBeTruthy();
    const select = (await view.findByRole('combobox')) as HTMLSelectElement;
    expect(select.value).toBe('manage');
    expect(select.disabled).toBe(true);
    expect(listAccountPermissions).toHaveBeenCalledWith(accountUser.id);
    expect(listSpaces).not.toHaveBeenCalled();
    expect(h.messageApi.error).not.toHaveBeenCalled();
  });

  it('explains admin and external access without replacing the direct grant', async () => {
    vi.mocked(listAccounts).mockResolvedValue([{ ...accountUser, role: 'admin' }]);
    vi.mocked(listSpaces).mockResolvedValue([{ ...spaceItem, source_kind: 'smb' }]);
    const view = render(<AccountSettings />);
    await view.findByText('member');
    await userEvent.click(view.getByRole('button', { name: 'accountSettings.spacePermissionsButton' }));
    expect(await view.findByText('spaceSettings.adminAccess')).toBeTruthy();
    expect(view.getByText('spaceSettings.externalReadOnly')).toBeTruthy();
    expect((view.getByRole('combobox') as HTMLSelectElement).value).toBe('manage');
  });

  it('preserves manage permission when account space permissions are loaded and saved', async () => {
    const user = userEvent.setup();
    const view = render(<AccountSettings />);

    await view.findByText('member');
    await user.click(view.getByRole('button', { name: 'accountSettings.spacePermissionsButton' }));

    const select = await view.findByRole('combobox');
    expect((select as HTMLSelectElement).value).toBe('manage');

    await user.click(view.getByRole('button', { name: 'accountSettings.save' }));

    expect(updateAccountPermissions).toHaveBeenCalledWith(accountUser.id, [
      { userId: accountUser.id, spaceId: spaceItem.id, permission: 'manage' },
    ]);
    expect(h.messageApi.success).toHaveBeenCalledWith('accountSettings.saveSpacePermissionsSuccess');
  });
});

it('searches nickname and username and opens permissions only for the selected account', async () => {
  const user = userEvent.setup();
  vi.mocked(listAccounts).mockResolvedValue([accountUser, { ...accountUser, id: 8, username: 'second', nickname: '하늘' }]);
  const view = render(<AccountSettings />);
  await user.click(await view.findByText('second'));
  expect(view.getByText('@second')).toBeTruthy();
  const search = view.getByRole('textbox');
  await user.type(search, 'MEMBER');
  expect(view.queryByText('@second')).toBeNull();
  await user.clear(search);
  await user.type(search, '하늘');
  await user.click(view.getByRole('button', { name: 'accountSettings.spacePermissionsButton' }));
  expect(listAccountPermissions).toHaveBeenCalledWith(8);
});
