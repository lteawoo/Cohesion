import { render } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import type { ChangeEvent, ReactNode } from 'react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import SpaceSettings from './SpaceSettings';
import { apiFetch } from '@/api/client';

const h = vi.hoisted(() => {
  const permissionsState = {
    permissions: [] as string[],
  };
  const storeState = {
    fetchSpaces: vi.fn<() => Promise<void>>(),
    renameSpace: vi.fn<(id: number, name: string) => Promise<void>>(),
    deleteSpace: vi.fn<(id: number) => Promise<void>>(),
  };
  const messageApi = {
    success: vi.fn(),
    error: vi.fn(),
  };
  const modalApi = {
    confirm: vi.fn(),
  };
  const t = (key: string, options?: Record<string, unknown>) => {
    if (options?.spaceName) {
      return `${key}:${String(options.spaceName)}`;
    }
    return key;
  };

  return {
    permissionsState,
    storeState,
    messageApi,
    modalApi,
    t,
  };
});

vi.mock('react-i18next', async (importOriginal) => ({
  ...await importOriginal<typeof import('react-i18next')>(),
  useTranslation: () => ({
    t: h.t,
  }),
}));

vi.mock('@ant-design/icons', () => ({
  ReloadOutlined: () => null,
}));

vi.mock('antd', () => {
  const App = Object.assign(
    ({ children }: { children: ReactNode }) => <div>{children}</div>,
    {
      useApp: () => ({
        message: h.messageApi,
        modal: h.modalApi,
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
    Card: ({ children, title, extra }: { children: ReactNode; title?: ReactNode; extra?: ReactNode }) => (
      <section>
        {title ? <h2>{title}</h2> : null}
        {extra}
        {children}
      </section>
    ),
    Input: ({
      value,
      onChange,
      onPressEnter,
      placeholder,
      disabled,
    }: {
      value?: string;
      onChange?: (event: ChangeEvent<HTMLInputElement>) => void;
      onPressEnter?: () => void;
      placeholder?: string;
      disabled?: boolean;
    }) => (
      <input
        value={value}
        onChange={onChange}
        onKeyDown={(event) => {
          if (event.key === 'Enter') {
            onPressEnter?.();
          }
        }}
        placeholder={placeholder}
        disabled={disabled}
      />
    ),
    InputNumber: ({
      value,
      onChange,
      placeholder,
      disabled,
    }: {
      value?: number | null;
      onChange?: (value: number | null) => void;
      placeholder?: string;
      disabled?: boolean;
    }) => (
      <input
        type="number"
        value={value ?? ''}
        onChange={(event) => onChange?.(event.target.value === '' ? null : Number(event.target.value))}
        placeholder={placeholder}
        disabled={disabled}
      />
    ),
    Select: ({
      value,
      onChange,
      options,
      placeholder,
      disabled,
    }: {
      value?: string | number;
      onChange?: (value: string | number | undefined) => void;
      options?: Array<{ value: string | number; label: ReactNode }>;
      placeholder?: string;
      disabled?: boolean;
    }) => (
      <select
        value={value ?? ''}
        onChange={(event) => {
          const selected = options?.find((item) => String(item.value) === event.target.value);
          onChange?.(selected?.value);
        }}
        disabled={disabled}
      >
        <option value="">{placeholder ?? ''}</option>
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
      dataSource: Array<Record<string, unknown>> | Record<string, unknown>;
      rowKey: string | ((item: Record<string, unknown>) => string | number);
    }) => {
      const rows = Array.isArray(dataSource) ? dataSource : [];

      return (
        <table>
          <tbody>
            {rows.map((item) => (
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
      );
    },
    Tag: ({ children }: { children: ReactNode }) => <span>{children}</span>,
    Typography: {
      Text: ({ children }: { children: ReactNode }) => <span>{children}</span>,
      Title: ({ children }: { children: ReactNode }) => <h4>{children}</h4>,
    },
  };
});

vi.mock('@/api/client', () => ({
  apiFetch: vi.fn(),
}));

vi.mock('@/features/auth/useAuth', () => ({
  useAuth: () => ({
    user: { permissions: h.permissionsState.permissions },
  }),
}));

vi.mock('@/stores/spaceStore', () => ({
  useSpaceStore: (selector: (state: typeof h.storeState) => unknown) => selector(h.storeState),
}));

function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: {
      'Content-Type': 'application/json',
    },
  });
}

function renderSection() {
  return render(
    <div>
      <SpaceSettings />
    </div>
  );
}

const usageItem = {
  spaceId: 1,
  spaceName: 'Alpha',
  usedBytes: 1024 * 1024,
  quotaBytes: 2 * 1024 * 1024,
  overQuota: false,
  scannedAt: '2026-03-06T12:00:00Z',
};

const accountItem = {
  id: 2,
  username: 'member',
  nickname: 'Member',
  role: 'user',
  createdAt: '2026-03-06T12:00:00Z',
  updatedAt: '2026-03-06T12:00:00Z',
};

const outsiderAccountItem = {
  id: 3,
  username: 'outsider',
  nickname: 'Outsider',
  role: 'user',
  createdAt: '2026-03-06T12:00:00Z',
  updatedAt: '2026-03-06T12:00:00Z',
};

describe('SpaceSettings', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    h.permissionsState.permissions = ['space.read', 'space.write'];
    h.storeState.fetchSpaces.mockResolvedValue();
    h.storeState.renameSpace.mockResolvedValue();
    h.storeState.deleteSpace.mockResolvedValue();
  });

  it('loads only the requested space and never falls back on stale or malformed IDs', async () => {
    h.permissionsState.permissions.push('account.read');
    vi.mocked(apiFetch).mockImplementation(async (url: string | URL | Request) =>
      jsonResponse(url === '/api/spaces/usage' ? [usageItem, { ...usageItem, spaceId: 2, spaceName: 'Beta' }] : []));
    const onPick = vi.fn();
    const view = render(<SpaceSettings requestedId="2" onPick={onPick} />);
    await vi.waitFor(() => expect(apiFetch).toHaveBeenCalledWith('/api/spaces/2/members'));
    expect(apiFetch).not.toHaveBeenCalledWith('/api/spaces/1/members');
    const picker = view.getAllByRole('combobox')[0];
    for (const id of ['333', '2xyz', '']) {
      view.rerender(<SpaceSettings requestedId={id} onPick={onPick} />);
      await view.findByText('spaceSettings.targetMissing');
      await view.findByRole('option', { name: 'Alpha' });
      expect(view.queryByText('spaceSettings.editSpace')).toBeNull();
    }
    await userEvent.selectOptions(picker, '1');
    expect(onPick).toHaveBeenCalledWith(1);
    view.rerender(<SpaceSettings requestedId="1" onPick={onPick} />);
    expect(view.getAllByRole('combobox')[0]).toBe(picker);
    expect(await view.findByText('spaceSettings.editSpace')).toBeTruthy();
  });

  it('keeps the other space draft when one space is saved', async () => {
    vi.mocked(apiFetch).mockImplementation(async () =>
      jsonResponse([usageItem, { ...usageItem, spaceId: 2, spaceName: 'Beta' }]));
    const user = userEvent.setup();
    const view = renderSection();
    const name = () => view.getByPlaceholderText('spaceSettings.spaceNamePlaceholder') as HTMLInputElement;
    const picker = await view.findByRole('combobox');
    await view.findByRole('option', { name: 'Alpha' });
    await user.type(name(), ' draft');
    await user.selectOptions(picker, '2');
    await user.type(name(), ' saved');
    await user.click(view.getByRole('button', { name: 'spaceSettings.saveAction' }));
    await vi.waitFor(() => expect(h.messageApi.success).toHaveBeenCalledWith('spaceSettings.saveSpaceSuccess'));
    expect(h.storeState.renameSpace).toHaveBeenCalledWith(2, 'Beta saved');
    await user.selectOptions(picker, '1');
    expect(name().value).toBe('Alpha draft');
    expect(h.modalApi.confirm).not.toHaveBeenCalled();
  });

  it('preserves a byte quota when only the name changes', async () => {
    vi.mocked(apiFetch).mockImplementation(async () => jsonResponse([{ ...usageItem, quotaBytes: 4096 }]));
    const view = renderSection();
    const user = userEvent.setup();
    await user.click(await view.findByText('spaceSettings.editSpace'));
    const nameInput = await view.findByPlaceholderText('spaceSettings.spaceNamePlaceholder');
    await user.clear(nameInput);
    await user.type(nameInput, 'Renamed');
    await user.click(view.getByRole('button', { name: 'spaceSettings.saveAction' }));
    expect(h.storeState.renameSpace).toHaveBeenCalledWith(1, 'Renamed');
    expect(apiFetch).not.toHaveBeenCalledWith('/api/spaces/1/quota', expect.anything());
  });

  it('discloses the space editor for writable users', async () => {
    vi.mocked(apiFetch).mockImplementation(async () => jsonResponse([usageItem]));

    const view = renderSection();
    const user = userEvent.setup();
    const edit = await view.findByText('spaceSettings.editSpace');
    const disclosure = edit.closest('details');
    expect(disclosure?.open).toBe(false);
    await user.click(edit);
    expect(disclosure?.open).toBe(true);

    const nameInput = await view.findByPlaceholderText('spaceSettings.spaceNamePlaceholder') as HTMLInputElement;
    expect(nameInput.value).toBe('Alpha');
    expect(view.getByText('spaceSettings.sectionSubtitle')).toBeTruthy();
    expect(view.getByRole('button', { name: 'spaceSettings.refresh' })).toBeTruthy();
    expect(view.getByRole('button', { name: 'spaceSettings.saveAction' })).toBeTruthy();
    expect(view.getByRole('button', { name: 'spaceSettings.deleteSpaceAction' })).toBeTruthy();
  });

  it('saves changed name and quota from the same space editor', async () => {
    vi.mocked(apiFetch).mockImplementation(async (input: string | URL | Request) => {
      if (input === '/api/spaces/1/quota') {
        return jsonResponse({ id: 1, quotaBytes: 3 * 1024 * 1024 });
      }
      return jsonResponse([usageItem]);
    });

    const user = userEvent.setup();
    const view = renderSection();

    await user.click(await view.findByText('spaceSettings.editSpace'));
    const nameInput = await view.findByPlaceholderText('spaceSettings.spaceNamePlaceholder');
    const quotaInput = view.getByDisplayValue('2') as HTMLInputElement;

    await user.clear(nameInput);
    await user.type(nameInput, 'Alpha Renamed');
    await user.clear(quotaInput);
    await user.type(quotaInput, '3');
    await user.click(view.getByRole('button', { name: 'spaceSettings.saveAction' }));

    await vi.waitFor(() => {
      expect(h.storeState.renameSpace).toHaveBeenCalledWith(1, 'Alpha Renamed');
      expect(apiFetch).toHaveBeenCalledWith('/api/spaces/1/quota', {
        method: 'PATCH',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ quotaBytes: 3 * 1024 * 1024 }),
      });
    });
    await vi.waitFor(() => {
      expect(h.storeState.fetchSpaces).toHaveBeenCalledTimes(2);
    });
    expect(h.messageApi.success).toHaveBeenCalledWith('spaceSettings.saveSpaceSuccess');
  });

  it('opens a confirmation modal and deletes the selected space from settings', async () => {
    vi.mocked(apiFetch).mockImplementation(async () => jsonResponse([usageItem]));

    const user = userEvent.setup();
    const view = renderSection();

    await user.click(await view.findByText('spaceSettings.editSpace'));
    await view.findByRole('button', { name: 'spaceSettings.deleteSpaceAction' });
    await user.click(view.getByRole('button', { name: 'spaceSettings.deleteSpaceAction' }));

    expect(h.modalApi.confirm).toHaveBeenCalledTimes(1);
    const confirmConfig = h.modalApi.confirm.mock.calls[0]?.[0] as { content: string; onOk?: () => Promise<void> };
    expect(confirmConfig.content).toBe('spaceSettings.deleteSpaceDescription:Alpha');

    await confirmConfig.onOk?.();

    expect(h.storeState.deleteSpace).toHaveBeenCalledWith(1);
    expect(h.messageApi.success).toHaveBeenCalledWith('spaceSettings.deleteSpaceSuccess');
    expect(apiFetch).toHaveBeenCalledTimes(2);
  });

  it('renders read-only details for users without space.write', async () => {
    h.permissionsState.permissions = ['space.read'];
    vi.mocked(apiFetch).mockImplementation(async () => jsonResponse([usageItem]));

    const view = renderSection();

    expect(await view.findByText('Alpha')).toBeTruthy();
    expect(view.queryByPlaceholderText('spaceSettings.spaceNamePlaceholder')).toBeNull();
    expect(view.queryByRole('button', { name: 'spaceSettings.saveAction' })).toBeNull();
    expect(view.queryByRole('button', { name: 'spaceSettings.deleteSpaceAction' })).toBeNull();
  });

  it('shows the measured file, trash, reservation and available bytes', async () => {
    const mib = 1024 * 1024;
    vi.mocked(apiFetch).mockResolvedValueOnce(jsonResponse([{
      ...usageItem, fileBytes: 768 * 1024, trashBytes: 256 * 1024, reservedBytes: 128 * 1024, availableBytes: 896 * 1024,
    }]));
    const view = renderSection();
    expect(await view.findByText('spaceSettings.availableUpload')).toBeTruthy();
    expect(view.getByText('spaceSettings.fileUsage').nextElementSibling?.textContent).toBe('768 KB');
    expect(view.getByText('spaceSettings.trashUsage').nextElementSibling?.textContent).toBe('256 KB');
    expect(view.getByText('spaceSettings.reservedUsage').nextElementSibling?.textContent).toBe('128 KB');
    expect(view.getByText('spaceSettings.availableUpload').nextElementSibling?.textContent).toBe('896 KB');
    expect(view.queryByText('spaceSettings.quotaReached')).toBeNull();

    vi.mocked(apiFetch).mockResolvedValueOnce(jsonResponse([{
      ...usageItem, fileBytes: mib, trashBytes: 0, reservedBytes: mib, availableBytes: 0,
    }]));
    const user = userEvent.setup();
    await user.click(view.getByRole('button', { name: 'spaceSettings.refresh' }));
    expect(await view.findByText('spaceSettings.quotaReached')).toBeTruthy();
    expect(view.getByText('spaceSettings.availableUpload').nextElementSibling?.textContent).toBe('0 B');
  });

  it('distinguishes unlimited, offline, over-limit and legacy entries', async () => {
    h.permissionsState.permissions = ['space.read'];
    const mib = 1024 * 1024;
    vi.mocked(apiFetch).mockResolvedValueOnce(jsonResponse([
      { ...usageItem, spaceName: 'Unlimited', quotaBytes: undefined, fileBytes: mib, trashBytes: 0, reservedBytes: 0, availableBytes: null },
      { ...usageItem, spaceId: 2, spaceName: 'Offline', unavailable: true, availableBytes: null },
      { ...usageItem, spaceId: 3, spaceName: 'Over limit', quotaBytes: mib, fileBytes: mib, trashBytes: 0, reservedBytes: 1, availableBytes: 0 },
      { ...usageItem, spaceId: 4, spaceName: 'Legacy' },
    ]));
    const view = renderSection();
    expect(await view.findByText('spaceSettings.usageUnavailable')).toBeTruthy();
    expect(view.getByText('spaceSettings.unlimited')).toBeTruthy();
    expect(view.getByText('spaceSettings.overQuotaTag')).toBeTruthy();
    expect(view.getByText('spaceSettings.columnUsage').nextElementSibling?.textContent).toBe('1 MB');
    expect(view.queryByText('spaceSettings.quotaReached')).toBeNull();
  });

  it('renders a read-only membership table for account readers', async () => {
    h.permissionsState.permissions = ['space.read', 'account.read'];
    vi.mocked(apiFetch).mockImplementation(async (input: string | URL | Request) => {
      if (input === '/api/accounts') {
        return jsonResponse([accountItem, outsiderAccountItem]);
      }
      if (input === '/api/spaces/1/members') {
        return jsonResponse([{ userId: 2, username: 'member', nickname: 'Member', role: 'user', permission: 'read' }]);
      }
      return jsonResponse([usageItem]);
    });

    const view = renderSection();

    expect(await view.findByText('spaceSettings.memberReadOnlyDescription')).toBeTruthy();
    expect(await view.findByText('member')).toBeTruthy();
    expect(view.queryByText('outsider')).toBeNull();
    expect(apiFetch).not.toHaveBeenCalledWith('/api/accounts');
    expect(view.queryByRole('button', { name: 'spaceSettings.saveMembersAction' })).toBeNull();
  });

  it('disables member writes until the selected space has loaded', async () => {
    h.permissionsState.permissions = ['space.read', 'space.write', 'account.read', 'account.write'];
    let finishLoading!: (response: Response) => void;
    const pending = new Promise<Response>(resolve => { finishLoading = resolve; });
    vi.mocked(apiFetch).mockImplementation(async (url: string | URL | Request) => {
      if (url === '/api/accounts') return jsonResponse([accountItem]);
      if (url === '/api/spaces/1/members') return jsonResponse([{ userId: 2, spaceId: 1, permission: 'write' }]);
      if (url === '/api/spaces/2/members') return pending;
      return jsonResponse([usageItem, { ...usageItem, spaceId: 2, spaceName: 'Beta', unavailable: true }]);
    });
    const view = renderSection();
    await view.findByText('member');
    expect(view.getAllByText('—')).toHaveLength(2);
    const [space] = view.getAllByRole('combobox');
    await userEvent.selectOptions(space, '2');
    const save = view.getByRole('button', { name: 'spaceSettings.saveMembersAction' }) as HTMLButtonElement;
    expect(save.disabled).toBe(true);
    expect(view.queryByText('member')).toBeNull();
    finishLoading(jsonResponse([]));
    await view.findByText('member');
    expect(save.disabled).toBe(true);
    await userEvent.selectOptions(view.getAllByRole('combobox')[1], 'read');
    expect(save.disabled).toBe(false);
    await userEvent.selectOptions(space, '1');
    expect(h.modalApi.confirm).toHaveBeenCalledWith(expect.objectContaining({ okText: 'drafts.discard' }));
    expect((space as HTMLSelectElement).value).toBe('2');
    await userEvent.click(view.getByRole('button', { name: 'drafts.reset' }));
    expect(save.disabled).toBe(true);
    await userEvent.selectOptions(space, '1');
    expect(h.modalApi.confirm).toHaveBeenCalledTimes(1);
    expect((space as HTMLSelectElement).value).toBe('1');
  });

  it('saves space member permissions for writable users', async () => {
    h.permissionsState.permissions = ['space.read', 'space.write', 'account.read', 'account.write'];
    vi.mocked(apiFetch).mockImplementation(async (input: string | URL | Request, init?: RequestInit) => {
      if (input === '/api/accounts') {
        return jsonResponse([accountItem]);
      }
      if (input === '/api/spaces/1/members' && init?.method === 'PUT') {
        return new Response(null, { status: 204 });
      }
      if (input === '/api/spaces/1/members') {
        return jsonResponse([{ userId: 2, username: 'member', nickname: 'Member', role: 'user', permission: 'read' }]);
      }
      return jsonResponse([usageItem]);
    });

    const user = userEvent.setup();
    const view = renderSection();

    await view.findByText('member');
    const selects = await view.findAllByRole('combobox');
    await user.selectOptions(selects[1] as HTMLSelectElement, 'write');
    await user.click(view.getByRole('button', { name: 'spaceSettings.saveMembersAction' }));

    await vi.waitFor(() => {
      expect(apiFetch).toHaveBeenCalledWith('/api/spaces/1/members', {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          members: [{ userId: 2, spaceId: 1, permission: 'write' }],
        }),
      });
    });
    expect(h.storeState.fetchSpaces).toHaveBeenCalled();
    expect(h.messageApi.success).toHaveBeenCalledWith('spaceSettings.saveMembersSuccess');
  });

  it('uses the same selection for capacity and editing without account access', async () => {
    vi.mocked(apiFetch).mockResolvedValueOnce(jsonResponse([usageItem,
      { ...usageItem, spaceId: 2, spaceName: 'Beta', unavailable: true }]));
    const view = renderSection();
    await view.findByText('Alpha');
    await userEvent.selectOptions(view.getByRole('combobox'), '2');
    await userEvent.click(view.getByText('spaceSettings.editSpace'));
    expect((view.getByPlaceholderText('spaceSettings.spaceNamePlaceholder') as HTMLInputElement).value).toBe('Beta');
    expect(view.getByText('spaceSettings.usageUnavailable').closest('.settings-group')).toBeTruthy();
    expect(view.queryByText('spaceSettings.memberTitle')).toBeNull();
  });
});
