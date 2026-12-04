import { render } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import type { ButtonHTMLAttributes, ReactNode } from 'react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import MainSider from './MainSider';

const h = vi.hoisted(() => {
  const deleteSpace = vi.fn();
  const permissionsState = {
    permissions: [] as string[],
  };
  const spaceState = {
    spaces: [{ id: 1, space_name: 'Alpha', can_write_files: false }],
    deleteSpace,
  };

  return {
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
    user: { permissions: h.permissionsState.permissions },
  }),
}));

vi.mock('@/stores/spaceStore', () => ({
  useSpaceStore: (selector: (state: typeof h.spaceState) => unknown) => selector(h.spaceState),
}));

vi.mock('@/features/space/components/DirectorySetupModal', () => ({
  default: ({ isOpen }: { isOpen: boolean }) => (
    <div data-testid="directory-setup-modal" data-open={isOpen ? 'true' : 'false'} />
  ),
}));

vi.mock('./SpaceNavigation', () => ({
  default: ({ onSelect }: { onSelect: (path: string, space: typeof h.spaceState.spaces[number]) => void }) => (
    <button type="button" onClick={() => onSelect('docs', h.spaceState.spaces[0])}>docs</button>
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
}));

vi.mock('antd', () => ({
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
    h.spaceState.spaces[0].can_write_files = false;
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
    expect(view.getByTestId('directory-setup-modal').getAttribute('data-open')).toBe('true');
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

  it('keeps the mobile drawer open during folder navigation and closes it from utility links', async () => {
    const user = userEvent.setup();
    const onPathSelect = vi.fn();
    const onClosePanel = vi.fn();
    h.permissionsState.permissions = ["file.read"];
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
    expect(onClosePanel).toHaveBeenCalledTimes(3);
  });
});
