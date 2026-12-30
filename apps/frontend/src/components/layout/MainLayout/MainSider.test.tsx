import { render } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import type { ButtonHTMLAttributes, ReactNode } from 'react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import MainSider from './MainSider';

const h = vi.hoisted(() => {
  const deleteSpace = vi.fn();
  const permissionsState = {
    permissions: [] as string[],
    role: 'user',
  };
  const spaceState = {
    spaces: [{ id: 1, space_name: 'Alpha', can_write_files: false }],
    deleteSpace,
  };

  return {
    navigate: vi.fn(),
    deleteSpace,
    permissionsState,
    spaceState,
  };
});

vi.mock('react-i18next', () => ({
  useTranslation: () => ({
    t: (key: string) => key,
  }),
}));

vi.mock('react-router', () => ({
  useNavigate: () => h.navigate,
  useLocation: () => ({ pathname: '/' }),
  NavLink: ({ to, onClick, children }: { to: string; onClick?: () => void; children: ReactNode }) => (
    <a href={to} onClick={(event) => {
      event.preventDefault();
      onClick?.();
    }}>{children}</a>
  ),
}));

vi.mock('@/features/auth/useAuth', () => ({
  useAuth: () => ({
    user: { permissions: h.permissionsState.permissions, role: h.permissionsState.role },
  }),
}));

vi.mock('@/stores/spaceStore', () => ({
  useSpaceStore: (selector: (state: typeof h.spaceState) => unknown) => selector(h.spaceState),
}));

vi.mock('@/features/externalStorage/GoogleDriveSetupGate', () => ({ default: () => <div data-testid="google-setup" /> }));
vi.mock('@/features/externalStorage/RemoteSpaceModal', () => ({ default: () => <div data-testid="smb-setup-modal" /> }));

vi.mock('@/features/space/components/DirectorySetupModal', () => ({
  default: ({ isOpen, onCreated }: { isOpen: boolean; onCreated?: (space: typeof h.spaceState.spaces[number]) => void }) => (
    <div data-testid="directory-setup-modal" data-open={isOpen ? 'true' : 'false'}>
      {isOpen && <button onClick={() => onCreated?.(h.spaceState.spaces[0])}>Create fixture</button>}
    </div>
  ),
}));

vi.mock('./SpaceNavigation', () => ({
  default: ({ onSelect, onManage }: {
    onSelect: (path: string, space: typeof h.spaceState.spaces[number]) => void;
    onManage?: (space: typeof h.spaceState.spaces[number]) => void;
  }) => (
    <>
      <button type="button" onClick={() => onSelect('docs', h.spaceState.spaces[0])}>docs</button>
      {onManage && <button onClick={() => onManage(h.spaceState.spaces[0])}>manage</button>}
    </>
  ),
}));

vi.mock('@/components/common/SidePanelShell', () => ({
  default: ({ title, leftAction, rightAction, children }: {
    title: string;
    leftAction?: ReactNode;
    rightAction?: ReactNode;
    children: ReactNode;
  }) => (
    <section>
      <h2>{title}</h2>
      {leftAction}
      {rightAction}
      {children}
    </section>
  ),
}));

vi.mock('@ant-design/icons', () => ({
  PlusOutlined: () => null,
  CloseOutlined: () => null,
  ShareAltOutlined: () => null,
  StarOutlined: () => null,
  PieChartOutlined: () => null,
  FolderOutlined: () => null,
  ApartmentOutlined: () => null,
  CloudOutlined: () => null,
}));

vi.mock('antd', () => ({
  Modal: ({ open, children }: { open: boolean; children: ReactNode }) => open ? <div role="dialog">{children}</div> : null,
  Button: ({
    children,
    onClick,
    ...props
  }: ButtonHTMLAttributes<HTMLButtonElement>) => (
    <button type="button" onClick={onClick} {...props}>
      {children}
    </button>
  ),
  Layout: {
    Sider: ({ children }: { children: ReactNode }) => (
      <aside data-testid="sider">{children}</aside>
    ),
  },
  App: {
    useApp: () => ({
      message: {
        success: vi.fn(),
        error: vi.fn(),
      },
      modal: {
        confirm: vi.fn(),
      },
    }),
  },
  theme: {
    useToken: () => ({
      token: {
        colorBgContainer: '#ffffff',
      },
    }),
  },
}));

describe('MainSider space write policy', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    h.permissionsState.permissions = [];
    h.permissionsState.role = 'user';
    h.spaceState.spaces[0].can_write_files = false;
  });

  it('requires both permissions and closes the panel before opening the requested settings', async () => {
    const onClosePanel = vi.fn();
    const panel = <MainSider containerType="panel" onClosePanel={onClosePanel} />;
    h.permissionsState.permissions = ['space.write'];
    const view = render(panel);
    expect(view.queryByText('manage')).toBeNull();
    h.permissionsState.permissions.push('space.read');
    view.rerender(<MainSider containerType="panel" onClosePanel={onClosePanel} />);
    await userEvent.click(view.getByText('manage'));
    expect(onClosePanel).toHaveBeenCalledOnce();
    expect(h.navigate).toHaveBeenCalledWith('/settings/spaces?spaceId=1');
  });

  it('shows add-space action and opens modal for users with space.write', async () => {
    h.permissionsState.permissions = ['space.write'];
    const user = userEvent.setup();

    const view = render(<MainSider />);

    const addButton = view.queryByRole('button', { name: 'mainSider.addSpace' });
    if (!addButton) {
      throw new Error('expected add-space button to be rendered');
    }

    expect(view.getByTestId('directory-setup-modal').getAttribute('data-open')).toBe('false');
    await user.click(addButton);
    expect(view.queryByRole('button', { name: 'SMB' })).toBeNull();
    expect(view.queryByRole('button', { name: 'Google Drive' })).toBeNull();
    await user.click(view.getByRole('button', { name: 'Local' }));
    expect(view.getByTestId('directory-setup-modal').getAttribute('data-open')).toBe('true');
  });

  it('opens the SMB setup after an administrator selects SMB', async () => {
    h.permissionsState.permissions = ['space.write'];
    h.permissionsState.role = 'admin';
    const user = userEvent.setup();
    const view = render(<MainSider />);

    await user.click(view.getByRole('button', { name: 'mainSider.addSpace' }));
    await user.click(view.getByRole('button', { name: 'SMB' }));
    expect(view.getByTestId('smb-setup-modal')).toBeTruthy();
  });

  it('shows Google Drive and opens its setup entry point for administrators', async () => {
    h.permissionsState.permissions = ['space.write'];
    h.permissionsState.role = 'admin';
    const user = userEvent.setup();
    const view = render(<MainSider />);

    await user.click(view.getByRole('button', { name: 'mainSider.addSpace' }));
    await user.click(view.getByRole('button', { name: 'Google Drive' }));
    expect(view.getByTestId('google-setup')).toBeTruthy();
  });

  it('hides add-space action and keeps modal closed without space.write', async () => {
    h.permissionsState.permissions = ['space.read'];
    const view = render(<MainSider />);

    expect(view.queryByRole('button', { name: 'mainSider.addSpace' })).toBeNull();
    expect(view.getByTestId('directory-setup-modal').getAttribute('data-open')).toBe('false');

    expect(view.queryByRole('link', { name: 'mainSider.trash' })).toBeNull();
    expect(view.getByRole('link', { name: 'myShares.title' }).getAttribute('href')).toBe('/my-shares');
    h.spaceState.spaces[0].can_write_files = true;
    view.rerender(<MainSider />);
    expect(view.getByRole('link', { name: 'mainSider.trash' }).getAttribute('href')).toBe('/trash');
  });

  it('reveals the new space in the mobile explorer after creation', async () => {
    h.permissionsState.permissions = ['space.write'];
    const user = userEvent.setup();
    const onPathSelect = vi.fn();
    const onClosePanel = vi.fn();
    const view = render(<MainSider containerType="panel" onPathSelect={onPathSelect} onClosePanel={onClosePanel} />);
    await user.click(view.getByRole('button', { name: 'mainSider.addSpace' }));
    await user.click(view.getByRole('button', { name: 'Local' }));
    await user.click(view.getByRole('button', { name: 'Create fixture' }));
    expect(onPathSelect).toHaveBeenCalledWith('', h.spaceState.spaces[0]);
    expect(onClosePanel).toHaveBeenCalledTimes(1);
  });

  it('keeps the mobile drawer open during folder navigation and closes it from utility links', async () => {
    const user = userEvent.setup();
    const onPathSelect = vi.fn();
    const onClosePanel = vi.fn();
    h.permissionsState.permissions = ["file.read", "space.read"];
    h.spaceState.spaces[0].can_write_files = true;
    const view = render(<MainSider containerType="panel" onPathSelect={onPathSelect} onClosePanel={onClosePanel} />);

    await user.click(view.getByRole('button', { name: 'docs' }));
    expect(onPathSelect).toHaveBeenCalledWith('docs', h.spaceState.spaces[0]);
    expect(onClosePanel).not.toHaveBeenCalled();
    await user.click(view.getByRole('link', { name: 'mainSider.trash' }));
    await user.click(view.getByRole('link', { name: 'myShares.title' }));
    const favorites = view.getByRole('link', { name: 'favorites.title' });
    expect(favorites.getAttribute('href')).toBe('/favorites');
    await user.click(favorites);
    const storage = view.getByRole("link", { name: "storage.title" });
    expect(storage.getAttribute("href")).toBe("/storage");
    await user.click(storage);
    expect(onClosePanel).toHaveBeenCalledTimes(4);
  });
});
