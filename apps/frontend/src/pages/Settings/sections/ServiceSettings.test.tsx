import { render } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { expect, it, vi } from 'vitest';
import { requestService } from '@/api/service';
import ServiceSettings from './ServiceSettings';

vi.mock('@/api/service', () => ({ requestService: vi.fn() }));
vi.mock('@/api/config', () => ({ waitForReconnect: vi.fn() }));
vi.mock('react-i18next', () => ({ useTranslation: () => ({ t: (key: string) => key }) }));

it('retries a failed status request and shows only supported actions', async () => {
  const user = userEvent.setup();
  const status = {
    manager: 'systemd', runtime: 'running', registration: 'registered',
    autoStart: 'disabled', recovery: 'on-failure', capabilities: ['autostart'],
  };
  vi.mocked(requestService).mockRejectedValueOnce(new Error('offline'))
    .mockResolvedValueOnce(status).mockResolvedValueOnce({ ...status, autoStart: 'boot' });
  const screen = render(<ServiceSettings writable />);
  await screen.findByText('serviceSettings.failed');
  await user.click(screen.getByText('serviceSettings.refresh'));
  const toggle = await screen.findByRole('switch');
  expect(screen.queryByText('serviceSettings.restart')).toBeNull();
  expect(screen.getByText('sudo systemctl restart cohesion.service')).toBeTruthy();
  expect(screen.queryByText('sudo systemctl enable cohesion.service')).toBeNull();
  toggle.focus();
  await user.keyboard(' ');
  await screen.findByText('serviceSettings.saved');
  expect(requestService).toHaveBeenLastCalledWith('autostart', true);
  expect(toggle.getAttribute('aria-checked')).toBe('true');
});

it('shows local systemd commands when the service account cannot control the unit', async () => {
  vi.mocked(requestService).mockResolvedValueOnce({
    manager: 'systemd', registration: 'registered', runtime: 'running',
    autoStart: 'disabled', recovery: 'on-failure', capabilities: [],
  });
  const screen = render(<ServiceSettings writable />);
  await screen.findByText('serviceSettings.running');
  expect(screen.queryByRole('switch')).toBeNull();
  expect(screen.queryByText('serviceSettings.restart')).toBeNull();
  expect(screen.getByText('sudo systemctl restart cohesion.service')).toBeTruthy();
  expect(screen.getByText('sudo systemctl enable cohesion.service')).toBeTruthy();
});

it('offers only the missing boot control when restart is authorized', async () => {
  vi.mocked(requestService).mockResolvedValueOnce({
    manager: 'systemd', registration: 'registered', runtime: 'running',
    autoStart: 'boot', recovery: 'on-failure', capabilities: ['restart'],
  });
  const screen = render(<ServiceSettings writable />);
  await screen.findByText('serviceSettings.restart');
  expect(screen.getByText('sudo systemctl disable cohesion.service')).toBeTruthy();
  expect(screen.queryByText('sudo systemctl restart cohesion.service')).toBeNull();
  expect(screen.queryByRole('switch')).toBeNull();
});
