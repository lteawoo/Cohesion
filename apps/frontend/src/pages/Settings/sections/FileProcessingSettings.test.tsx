import { act, render } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, expect, it, vi } from 'vitest';
import { apiFetch } from '@/api/client';
import FileProcessingSettings from './FileProcessingSettings';

const session = vi.hoisted(() => ({ user: { id: 1, role: 'admin' } }));
vi.mock('@/features/auth/useAuth', () => ({ useAuth: () => session }));
vi.mock('@/api/client', () => ({ apiFetch: vi.fn() }));
vi.mock('react-i18next', () => ({
  useTranslation: () => ({ t: (key: string, options?: { count?: number }) =>
    options?.count === undefined ? key : key + '-' + options.count }),
}));

const space = { spaceId: 3, spaceName: 'Films', pending: 2, running: 1, failed: 2, retryable: 1, offline: false, scanning: false };
const summary = (count = 2, retryable = 1) => Response.json({ ffmpegAvailable: false,
  spaces: [{ ...space, failed: count, retryable }] });
const failure = (path: string, state = 'failed') => ({ path, state, reason: 'decodeFailed' });
const detail = (path: string, state = 'failed', nextCursor = '') => Response.json({ items: [failure(path, state)], nextCursor });
beforeEach(() => {
  vi.mocked(apiFetch).mockReset();
  session.user = { id: 1, role: 'admin' };
});

it('never requests the admin resource for another role and discards a late response after a session change', async () => {
  let finish!: (response: Response) => void;
  session.user.role = 'user';
  vi.mocked(apiFetch).mockImplementationOnce(() => new Promise(resolve => { finish = resolve; }));
  const view = render(<FileProcessingSettings />);
  expect(apiFetch).not.toHaveBeenCalled();
  session.user.role = 'admin';
  view.rerender(<FileProcessingSettings />);
  session.user = { id: 2, role: 'user' };
  view.rerender(<FileProcessingSettings />);
  await act(async () => { finish(summary()); });
  expect(view.queryByText('Films')).toBeNull();
  expect(apiFetch).toHaveBeenCalledTimes(1);
});

it('fetches relative paths on expansion, pages with opaque cursors and ignores a stale page after navigation', async () => {
  const user = userEvent.setup();
  let finish!: (response: Response) => void;
  vi.mocked(apiFetch).mockResolvedValueOnce(summary()).mockResolvedValueOnce(detail('films/first.mkv', 'failed', 'a+/='))
    .mockImplementationOnce(() => new Promise(resolve => { finish = resolve; }))
    .mockResolvedValueOnce(detail('films/current.mkv'));
  const view = render(<FileProcessingSettings />);
  await view.findByRole('heading', { name: 'Films' });
  expect(apiFetch).toHaveBeenCalledTimes(1);
  expect(view.getByText('processing.installHint')).toBeTruthy();
  await user.click(view.getByRole('button', { name: 'processing.unresolved-2' }));
  await view.findByText('films/first.mkv');
  expect(view.getByText('fileOperations.thumbnailFailure.decodeFailed')).toBeTruthy();
  await user.click(view.getByRole('button', { name: 'processing.next' }));
  expect(apiFetch).toHaveBeenLastCalledWith('/api/library/processing/3/failures?limit=50&cursor=a%2B%2F%3D', expect.any(Object));
  await user.click(view.getByRole('button', { name: 'processing.unresolved-2' }));
  await user.click(view.getByRole('button', { name: 'processing.unresolved-2' }));
  await view.findByText('films/current.mkv');
  await act(async () => { finish(detail('late/private.mkv')); });
  expect(view.queryByText('late/private.mkv')).toBeNull();
});

it('refreshes unresolved states after an explicit retry and removes successful paths from the open panel', async () => {
  const user = userEvent.setup();
  let state = 'failed';
  vi.mocked(apiFetch).mockImplementation(async (url: RequestInfo | URL, options?: RequestInit) => {
    if (options?.method === 'POST') {
      state = 'queued';
      return new Response(null, { status: 204 });
    }
    if (url === '/api/library/processing') return summary(state === 'done' ? 0 : 1, state === 'failed' ? 1 : 0);
    if (state === 'done') return Response.json({ items: [], nextCursor: '' });
    return detail('films/winter.mkv', state);
  });
  const view = render(<FileProcessingSettings />);
  await user.click(await view.findByRole('button', { name: 'processing.unresolved-1' }));
  await view.findByText('films/winter.mkv');
  expect(apiFetch).toHaveBeenCalledTimes(2);
  await user.click(view.getByText('processing.retry'));
  await view.findByText('processing.queued');
  expect(view.queryByRole('button', { name: 'processing.retry' })).toBeNull();
  expect(apiFetch).toHaveBeenCalledWith('/api/spaces/3/jobs/retry', expect.objectContaining({ method: 'POST' }));
  state = 'done';
  act(() => window.dispatchEvent(new Event('focus')));
  await vi.waitFor(() => expect(view.queryByText('films/winter.mkv')).toBeNull());
  expect(view.queryByText('fileOperations.retrySpaceRequested')).toBeNull();
});

it('offers recovery for a failed read without retaining old file details', async () => {
  const user = userEvent.setup();
  let denied = false;
  vi.mocked(apiFetch).mockImplementation(async (url: RequestInfo | URL) => {
    if (url === '/api/library/processing') return summary();
    return denied ? new Response(null, { status: 403 }) : detail('restored.mkv');
  });
  const view = render(<FileProcessingSettings />);
  await user.click(await view.findByRole('button', { name: 'processing.unresolved-2' }));
  await view.findByText('restored.mkv');
  denied = true;
  act(() => window.dispatchEvent(new Event('focus')));
  await view.findByRole('alert');
  expect(view.queryByText('restored.mkv')).toBeNull();
  denied = false;
  await user.click(view.getByText('processing.reload'));
  await view.findByText('restored.mkv');
  expect(view.queryByRole('alert')).toBeNull();
});

it('shows the affected space before opening diagnostics and links to failures', async () => {
  const user = userEvent.setup();
  vi.mocked(apiFetch).mockResolvedValueOnce(Response.json({ slots: 2, ffmpegAvailable: true,
    spaces: [{ ...space, diagnostics: { watch: 'degraded', nextRetry: 123456, thumbnailStalled: true } }] }))
    .mockResolvedValueOnce(detail('film.mp4'));
  const view = render(<FileProcessingSettings />);
  await view.findByText('diagnostics.watchIssue');
  expect(view.getByText('diagnostics.thumbnailIssue')).toBeTruthy();
  expect(view.container.querySelectorAll('.processing-warning button')).toHaveLength(2);
  const summary = view.container.querySelector('summary')!;
  expect(summary.parentElement?.hasAttribute('open')).toBe(false);
  await user.click(summary);
  expect(summary.parentElement?.hasAttribute('open')).toBe(true);
  expect(view.getByText(/diagnostics.retry/)).toBeTruthy();
  await user.click(view.getByText('diagnostics.view'));
  await view.findByText('film.mp4');
});

it('shows failures only for the chosen space and keeps estimates scoped', async () => {
  const user = userEvent.setup();
  const diagnostics = { watch: 'healthy', eta: 80 };
  vi.mocked(apiFetch).mockResolvedValueOnce(Response.json({ slots: 2, ffmpegAvailable: true, spaces: [
    { ...space, failed: 0, diagnostics }, { ...space, spaceId: 4, spaceName: 'Photos', diagnostics },
  ] })).mockResolvedValueOnce(detail('photo.jpg'));
  const view = render(<FileProcessingSettings />);
  await view.findByRole('heading', { name: 'Films' });
  expect(view.container.querySelector('.processing-overview dl')?.textContent).not.toContain('diagnostics.minutes');
  await user.click(view.getByRole('button', { name: /Photos/ }));
  await user.click(view.getByRole('button', { name: 'processing.unresolved-2' }));
  expect(apiFetch).toHaveBeenLastCalledWith('/api/library/processing/4/failures?limit=50', expect.anything());
  await view.findByText('photo.jpg');
  await user.click(view.getByRole('button', { name: /Films/ }));
  expect(view.queryByText('photo.jpg')).toBeNull();
});
