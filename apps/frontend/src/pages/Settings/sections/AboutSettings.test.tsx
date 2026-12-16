import { render } from '@testing-library/react';
import type { ButtonHTMLAttributes, ReactNode } from 'react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import AboutSettings from './AboutSettings';

const h = vi.hoisted(() => {
  const messageApi = {
    info: vi.fn(),
    error: vi.fn(),
  };
  const useUpdateCheck = vi.fn();
  const useSystemVersion = vi.fn();
  const useSelfUpdate = vi.fn();

  return {
    i18n: { resolvedLanguage: 'en' },
    messageApi,
    useUpdateCheck,
    useSystemVersion,
    useSelfUpdate,
  };
});

vi.mock('@/features/auth/useAuth', () => ({
  useAuth: () => ({ user: { permissions: ['account.write', 'server.config.read', 'server.config.write'] } }),
}));

vi.mock('react-i18next', () => ({
  useTranslation: () => ({
    i18n: h.i18n,
    t: (key: string) => key,
  }),
}));

vi.mock('@/features/status/hooks/useUpdateCheck', () => ({
  useUpdateCheck: () => h.useUpdateCheck(),
}));

vi.mock('@/features/status/hooks/useSystemVersion', () => ({
  useSystemVersion: () => h.useSystemVersion(),
}));

vi.mock('@/features/status/hooks/useSelfUpdate', () => ({
  useSelfUpdate: () => h.useSelfUpdate(),
}));

vi.mock('../components/SettingSectionHeader', () => ({
  default: ({ title, subtitle }: { title: string; subtitle: string }) => (
    <div>
      <h2>{title}</h2>
      <p>{subtitle}</p>
    </div>
  ),
}));

vi.mock('antd', () => ({
  App: {
    useApp: () => ({
      message: h.messageApi,
    }),
  },
  Button: ({
    'aria-label': ariaLabel,
    children,
    onClick,
    disabled,
    loading,
  }: ButtonHTMLAttributes<HTMLButtonElement> & { loading?: boolean }) => (
    <button type="button" aria-label={ariaLabel} onClick={onClick} disabled={disabled || loading}>
      {children}
    </button>
  ),
  Card: ({ children, title }: { children: ReactNode; title?: ReactNode }) => (
    <section>
      {title}
      {children}
    </section>
  ),
  Space: ({ children }: { children: ReactNode }) => <div>{children}</div>,
  Typography: {
    Text: ({ children }: { children: ReactNode; type?: string; code?: boolean }) => <span>{children}</span>,
  },
}));

describe('AboutSettings', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    h.i18n.resolvedLanguage = 'en';
    h.useUpdateCheck.mockReturnValue({
      updateInfo: {
        currentVersion: 'v0.5.17',
        latestVersion: 'v0.5.18',
        updateAvailable: true,
        releaseUrl: 'https://github.com/lteawoo/Cohesion/releases/latest',
        checkedAt: '2026-03-07T00:00:00Z',
      },
    });
    h.useSystemVersion.mockReturnValue({
      versionInfo: {
        version: 'v0.5.17',
        commit: 'abc123',
        buildDate: '2026-03-07T00:00:00Z',
        os: 'linux',
        installChannel: 'direct',
      },
    });
    h.useSelfUpdate.mockReturnValue({
      status: null,
      isStarting: false,
      isUpdating: false,
      startUpdate: vi.fn().mockResolvedValue(undefined),
    });
  });

  it('switches site links with the language and keeps GitHub and release notes unchanged', () => {
    const view = render(<AboutSettings />);
    for (const [language, prefix] of [['en', ''], ['ko', 'ko/'], ['ko-KR', 'ko/'], ['en-US', '']]) {
      h.i18n.resolvedLanguage = language;
      view.rerender(<AboutSettings />);
      const site = `https://cohesion.taeu.dev/${prefix}`;
      const repo = 'https://github.com/lteawoo/Cohesion';
      for (const [name, href] of [
        ['aboutSettings.website', site],
        ['aboutSettings.userGuide', `${site}docs/getting-started/`],
        ['aboutSettings.changelog', `${site}changelog/`],
        ['aboutSettings.reportIssue', `${repo}/issues`],
        ['aboutSettings.github', repo],
        ['aboutSettings.taeu', 'https://taeu.dev'],
        ['aboutSettings.releaseNotes', `${repo}/releases/latest`],
      ]) {
        const link = view.getByRole('link', { name });
        expect(link.getAttribute('href')).toBe(href);
        expect(link.getAttribute('rel')).toBe('noreferrer');
        expect(link.getAttribute('target')).toBe('_blank');
      }
      for (const name of ['aboutSettings.github', 'aboutSettings.taeu']) {
        const link = view.getByRole('link', { name });
        expect(link.title).toBe(name);
        expect(link.textContent).toBe('');
        expect(link.querySelector('svg, img')).toBeTruthy();
      }
    }
  });

  it('shows Homebrew guidance for Homebrew installs', () => {
    h.useSystemVersion.mockReturnValue({
      versionInfo: {
        version: 'v0.5.17',
        commit: 'abc123',
        buildDate: '2026-03-07T00:00:00Z',
        os: 'linux',
        installChannel: 'homebrew',
      },
    });

    const view = render(<AboutSettings />);

    expect(view.getByText('aboutSettings.homebrewUpdateHint')).toBeTruthy();
    expect(view.getByText('aboutSettings.homebrewUpdateDetail')).toBeTruthy();
    expect(view.getByText('brew upgrade cohesion')).toBeTruthy();
    expect(view.queryByRole('button', { name: 'aboutSettings.updateNow' })).toBeNull();
  });

  it('shows package guidance for package-managed Linux installs', () => {
    h.useSystemVersion.mockReturnValue({
      versionInfo: {
        version: 'v0.5.17',
        commit: 'abc123',
        buildDate: '2026-03-07T00:00:00Z',
        os: 'linux',
        installChannel: 'package',
      },
    });

    const view = render(<AboutSettings />);

    expect(view.getByText('aboutSettings.packageUpdateHint')).toBeTruthy();
    expect(view.getByText('aboutSettings.packageUpdateDetail')).toBeTruthy();
    expect(view.getByText('sudo dpkg -i ./cohesion_<version>_<arch>.deb')).toBeTruthy();
    expect(view.getByText('sudo rpm -Uvh ./cohesion-<version>-1.<arch>.rpm')).toBeTruthy();
    expect(view.queryByRole('button', { name: 'aboutSettings.updateNow' })).toBeNull();
  });

  it('shows direct-install guidance instead of the update button on macOS', () => {
    h.useSystemVersion.mockReturnValue({
      versionInfo: {
        version: 'v0.5.17',
        commit: 'abc123',
        buildDate: '2026-03-07T00:00:00Z',
        os: 'darwin',
        installChannel: 'direct',
      },
    });

    const view = render(<AboutSettings />);

    expect(view.getByText('aboutSettings.macOsDirectUpdateHint')).toBeTruthy();
    expect(view.getByText('aboutSettings.macOsDirectUpdateDetail')).toBeTruthy();
    expect(view.getByText('brew install lteawoo/cohesion/cohesion')).toBeTruthy();
    expect(view.queryByRole('button', { name: 'aboutSettings.updateNow' })).toBeNull();
  });

  it('shows systemd guidance for Linux service installs', () => {
    h.useSystemVersion.mockReturnValue({
      versionInfo: {
        version: 'v0.5.17',
        commit: 'abc123',
        buildDate: '2026-03-07T00:00:00Z',
        os: 'linux',
        installChannel: 'systemd',
      },
    });

    const view = render(<AboutSettings />);

    expect(view.getByText('aboutSettings.systemdUpdateHint')).toBeTruthy();
    expect(view.getByText('aboutSettings.systemdUpdateDetail')).toBeTruthy();
    expect(view.getByText('sudo ./install.sh --user <service-user>')).toBeTruthy();
    expect(view.queryByRole('button', { name: 'aboutSettings.updateNow' })).toBeNull();
  });

  it('shows Compose guidance and hides the native updater for Docker installs', () => {
    h.useSystemVersion.mockReturnValue({
      versionInfo: {
        version: 'v0.5.17',
        os: 'linux',
        installChannel: 'docker',
      },
    });

    const view = render(<AboutSettings />);

    expect(view.getByText('aboutSettings.dockerUpdateHint')).toBeTruthy();
    expect(view.getByText('docker compose up -d --build')).toBeTruthy();
    expect(view.queryByRole('button', { name: 'aboutSettings.updateNow' })).toBeNull();
  });

  it('keeps a previous successful installation separate from an available update', () => {
    h.useSelfUpdate.mockReturnValue({ status: { operation: 'update', state: 'succeeded',
      targetVersion: 'v0.5.17', updatedAt: '2026-03-07T10:00:00Z', message: 'old success' } });
    const view = render(<AboutSettings />);
    expect(view.getByText('aboutSettings.latestVersion')).toBeTruthy();
    expect(view.getByText('v0.5.18')).toBeTruthy();
    expect(view.getByText('aboutSettings.lastInstall')).toBeTruthy();
    expect(view.getByText(/v0.5.17 ·/)).toBeTruthy();
    expect(view.queryByText('old success')).toBeNull();
  });

  it('offers retry after a failed check and ignores unrelated restart history', () => {
    const refetch = vi.fn();
    h.useUpdateCheck.mockReturnValue({ updateInfo: { currentVersion: 'v0.5.17', error: 'offline' }, refetch });
    h.useSystemVersion.mockReturnValue({ versionInfo: { os: 'windows', version: '0.5.17' }, refetch: vi.fn() });
    h.useSelfUpdate.mockReturnValue({ status: { operation: 'restart', state: 'succeeded', message: 'restarted' } });
    const view = render(<AboutSettings />);
    expect(view.getByText('aboutSettings.checkFailed')).toBeTruthy();
    expect(view.queryByText('aboutSettings.reinstallNow')).toBeNull();
    expect(view.queryByText('restarted')).toBeNull();
    view.getByRole('button', { name: 'aboutSettings.retryCheck' }).click();
    expect(refetch).toHaveBeenCalledOnce();
  });

  it('shows a previous install error while keeping the latest release available', () => {
    h.useSelfUpdate.mockReturnValue({ status: { operation: 'update', state: 'failed',
      targetVersion: 'v0.5.18', error: 'Download failed' } });
    const view = render(<AboutSettings />);
    expect(view.getByText('aboutSettings.lastFailure')).toBeTruthy();
    expect(view.getByText('Download failed')).toBeTruthy();
    expect(view.getByRole('button', { name: 'aboutSettings.updateNow' })).toBeTruthy();
  });

  it('announces an installation in progress and hides installation controls', () => {
    h.useSelfUpdate.mockReturnValue({ isUpdating: true, status: { operation: 'update',
      state: 'downloading', message: 'Downloading' } });
    const view = render(<AboutSettings />);
    expect(view.getByText('aboutSettings.updateInProgress')).toBeTruthy();
    expect(view.getByText('Downloading')).toBeTruthy();
    expect(view.queryByRole('button', { name: 'aboutSettings.updateNow' })).toBeNull();
    expect(view.queryByRole('button', { name: 'aboutSettings.checkAgain' })).toBeNull();
  });

  it('keeps reinstall under installation options only for matching versions', async () => {
    const startUpdate = vi.fn();
    h.useSelfUpdate.mockReturnValue({ status: null, startUpdate });
    h.useUpdateCheck.mockReturnValue({ updateInfo: { currentVersion: 'v0.5.17',
      latestVersion: '0.5.17', updateAvailable: false } });
    const view = render(<AboutSettings />);
    expect(view.getByText('aboutSettings.currentTitle')).toBeTruthy();
    view.getByText('aboutSettings.installOptions').click();
    view.getByText('aboutSettings.reinstallNow').click();
    await vi.waitFor(() => expect(startUpdate).toHaveBeenCalledWith(true));
  });

  it('starts self-update on Linux', async () => {
    const startUpdate = vi.fn().mockResolvedValue(undefined);
    h.useSelfUpdate.mockReturnValue({
      status: null,
      isStarting: false,
      isUpdating: false,
      startUpdate,
    });

    const view = render(<AboutSettings />);

    view.getByRole('button', { name: 'aboutSettings.updateNow' }).click();

    await vi.waitFor(() => {
      expect(startUpdate).toHaveBeenCalledWith(false);
      expect(h.messageApi.info).toHaveBeenCalledWith('aboutSettings.updateStartHint');
    });
  });
});
