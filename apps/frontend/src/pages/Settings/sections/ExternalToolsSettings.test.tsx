import { render } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter } from 'react-router';
import { expect, it, vi } from 'vitest';
import { apiFetch } from '@/api/client';
import ExternalToolsSettings from './ExternalToolsSettings';

vi.mock('@/api/client', () => ({ apiFetch: vi.fn() }));
vi.mock('react-i18next', () => ({ useTranslation: () => ({ t: (key: string) => key }) }));

it('opens a linked tool, distinguishes partial support, then refreshes both capabilities', async () => {
  const report = (ready: boolean) => Response.json([{
    id: 'ffmpeg', binaries: [{ name: 'ffmpeg', version: '8.0.1' }, { name: 'ffprobe' }],
    canInstall: !ready, os: 'windows', channel: 'direct', capabilities: { thumbnail: true, transcode: ready },
  }]);
  vi.mocked(apiFetch).mockResolvedValueOnce(report(false)).mockResolvedValueOnce(report(true));
  const view = render(<MemoryRouter initialEntries={['/settings/external-tools#ffmpeg']}><ExternalToolsSettings /></MemoryRouter>);
  expect(await view.findByText('tools.missing')).toBeTruthy();
  expect(view.getByText(/tools.partial/)).toBeTruthy();
  await userEvent.click(view.getByRole('button', { name: 'tools.install' }));
  expect(await view.findByText('tools.installed')).toBeTruthy();
  expect(apiFetch).toHaveBeenLastCalledWith('/api/external-tools/ffmpeg/install', expect.objectContaining({ method: 'POST' }));
  expect(view.queryByRole('button', { name: 'tools.install' })).toBeNull();
});

it('opens a single tool by default and lets the user collapse its diagnostics', async () => {
  vi.mocked(apiFetch).mockResolvedValueOnce(Response.json([{
    id: 'ffmpeg', binaries: [{ name: 'ffmpeg', path: '/usr/bin/ffmpeg', version: '8' }],
    canInstall: false, os: 'linux', capabilities: { thumbnail: true },
  }]));
  const view = render(<MemoryRouter><ExternalToolsSettings /></MemoryRouter>);
  const toggle = await view.findByRole('button', { name: /tools.ffmpegPurpose/ });
  expect(toggle.getAttribute('aria-expanded')).toBe('true');
  expect(view.getByText('/usr/bin/ffmpeg')).toBeTruthy();
  await userEvent.setup().click(toggle);
  expect(view.queryByText('/usr/bin/ffmpeg')).toBeNull();
  expect(toggle.getAttribute('aria-expanded')).toBe('false');
});
