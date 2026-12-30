import { MemoryRouter } from "react-router";
import type { ReactNode } from 'react';
import { render } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { useTransferCenterStore } from '@/stores/transferCenterStore';
import { apiFetch } from '@/api/client';
import { useSpaceStore } from '@/stores/spaceStore';
import TransferPanel from './TransferPanel';
import type { LibraryJob } from '../../hooks/useLibraryActivity';

const auth = vi.hoisted(() => ({ user: { id: 123, permissions: ['file.read', 'file.write'] } }));
vi.mock('@/features/auth/useAuth', () => ({ useAuth: () => auth }));
vi.mock('@/api/client', async original => ({ ...await original<typeof import('@/api/client')>(), apiFetch: vi.fn() }));
beforeEach(() => {
  localStorage.clear();
  auth.user.permissions = ['file.read', 'file.write'];
  useSpaceStore.getState().clearSpaces();
  vi.mocked(apiFetch).mockReset();
});

vi.mock('react-i18next', async (importOriginal) => ({
  ...await importOriginal<typeof import('react-i18next')>(),
  useTranslation: () => ({
    t: (key: string) => key,
  }),
}));

vi.mock('@/components/common/BottomSheet', () => ({
  default: ({ open, children }: { open: boolean; children: ReactNode }) => (
    open ? <div data-testid="mock-bottom-sheet">{children}</div> : null
  ),
}));

vi.mock('antd', async () => {
  const actual = await vi.importActual<Record<string, unknown>>('antd');
  return {
    ...actual,
    theme: {
      useToken: () => ({
        token: {
          colorPrimary: '#1677ff',
          colorBgContainer: '#fff',
          colorBgElevated: '#fff',
          colorBorderSecondary: '#d9d9d9',
          boxShadowSecondary: '0 8px 24px rgba(0,0,0,0.12)',
          boxShadowTertiary: '0 12px 32px rgba(0,0,0,0.16)',
        },
      }),
    },
  };
});

describe('TransferPanel', () => {
  beforeEach(() => {
    useTransferCenterStore.getState().reset();
  });

  it('renders a stacked desktop transfer center and clears completed rows', async () => {
    const user = userEvent.setup();
    const cancelUpload = vi.fn();

    useTransferCenterStore.getState().upsertTransfer({
      id: 'completed-1',
      kind: 'download',
      name: 'report.pdf',
      status: 'handed_off',
      updatedAt: 1,
    });
    useTransferCenterStore.getState().upsertTransfer({
      id: 'active-1',
      kind: 'upload',
      name: 'active.bin',
      status: 'uploading',
      loaded: 8,
      total: 16,
      progressPercent: 50,
      updatedAt: 2,
    });

    const view = render(<TransferPanel isMobile={false} onCancelUpload={cancelUpload} />);

    expect(view.getByTestId('transfer-center-trigger')).toBeTruthy();
    const desktopList = view.getByTestId('transfer-center-list') as HTMLDivElement;
    expect(desktopList.style.overflowY).toBe('auto');
    expect(desktopList.style.maxHeight).toBe('420px');
    const rowLabels = view.getAllByText(/active\.bin|report\.pdf/);
    expect(rowLabels[0].textContent).toContain('active.bin');
    expect(rowLabels[1].textContent).toContain('report.pdf');
    expect(view.getAllByText('fileOperations.transferStatusHandedOff').length).toBeGreaterThan(0);
    expect(view.getByText('50%')).toBeTruthy();
    expect(view.queryByText('100%')).toBeNull();

    await user.click(view.getByText('fileOperations.cancelTransfer'));
    expect(cancelUpload).toHaveBeenCalledWith('active-1');

    await user.click(view.getByTestId('transfer-center-clear-completed'));
    expect(view.queryByText('report.pdf')).toBeNull();
    expect(view.getByText('active.bin')).toBeTruthy();
  });

  it('allows queued archive rows to be canceled from the stacked panel', async () => {
    const user = userEvent.setup();
    const cancelUpload = vi.fn();

    useTransferCenterStore.getState().upsertTransfer({
      id: 'archive-queued-1',
      kind: 'archive',
      name: 'docs.zip',
      status: 'queued',
      processedItems: 0,
      totalItems: 0,
      processedSourceBytes: 0,
      totalSourceBytes: 0,
      updatedAt: 3,
    });

    const view = render(<TransferPanel isMobile={false} onCancelUpload={cancelUpload} />);

    await user.click(view.getByText('fileOperations.cancelTransfer'));
    expect(cancelUpload).toHaveBeenCalledWith('archive-queued-1');
  });

  it('allows running archive rows to be canceled from the stacked panel', async () => {
    const user = userEvent.setup();
    const cancelUpload = vi.fn();

    useTransferCenterStore.getState().upsertTransfer({
      id: 'archive-running-1',
      kind: 'archive',
      name: 'docs.zip',
      status: 'running',
      processedItems: 2,
      totalItems: 4,
      processedSourceBytes: 200,
      totalSourceBytes: 400,
      updatedAt: 4,
    });

    const view = render(<TransferPanel isMobile={false} onCancelUpload={cancelUpload} />);

    await user.click(view.getByText('fileOperations.cancelTransfer'));
    expect(cancelUpload).toHaveBeenCalledWith('archive-running-1');
  });

  it('renders retry actions for terminal archive rows', async () => {
    const user = userEvent.setup();
    const retryTransfer = vi.fn();

    useTransferCenterStore.getState().upsertTransfer({
      id: 'archive-failed-1',
      kind: 'archive',
      name: 'docs.zip',
      status: 'failed',
      processedItems: 1,
      totalItems: 4,
      processedSourceBytes: 100,
      totalSourceBytes: 400,
      updatedAt: 5,
    });

    const view = render(
      <TransferPanel
        isMobile={false}
        onCancelUpload={vi.fn()}
        onRetryTransfer={retryTransfer}
      />
    );

    await user.click(view.getByText('fileOperations.retryTransfer'));
    expect(retryTransfer).toHaveBeenCalledWith('archive-failed-1');
  });

  it('renders long transfer names with middle truncation while preserving the extension', () => {
    useTransferCenterStore.getState().upsertTransfer({
      id: 'long-name-1',
      kind: 'download',
      name: 'abcdefghijklmnopqrstuvwxyz1234567890.pdf',
      status: 'handed_off',
      updatedAt: 4,
    });

    const view = render(<TransferPanel isMobile={false} onCancelUpload={vi.fn()} />);

    expect(view.getByText('abcdefghijklmnopqr...4567890.pdf')).toBeTruthy();
    expect(view.queryByText('abcdefghijklmnopqrstuvwxyz1234567890.pdf')).toBeNull();
  });

  it('shows request-state download rows without numeric direct-download progress', () => {
    const cancelUpload = vi.fn();
    useTransferCenterStore.getState().upsertTransfer({
      id: 'download-running-1',
      kind: 'download',
      name: 'manual.pdf',
      status: 'running',
      updatedAt: 5,
    });

    const view = render(<TransferPanel isMobile={false} onCancelUpload={cancelUpload} />);

    expect(view.getAllByText('fileOperations.transferStatusRequesting').length).toBeGreaterThan(0);
    expect(view.queryByText('0%')).toBeNull();
    expect(view.queryByText('100%')).toBeNull();
    expect(view.getByText('fileOperations.cancelTransfer')).toBeTruthy();
  });

  it('opens the mobile transfer sheet from the floating trigger', async () => {
    const user = userEvent.setup();

    useTransferCenterStore.getState().upsertTransfer({
      id: 'download-1',
      kind: 'download',
      name: 'manual.pdf',
      status: 'handed_off',
    });
    useTransferCenterStore.getState().setOpen(false);

    const view = render(<TransferPanel isMobile onCancelUpload={vi.fn()} />);

    expect(view.queryByTestId('mock-bottom-sheet')).toBeNull();
    await user.click(view.getByTestId('transfer-center-trigger'));
    expect(view.getByTestId('mock-bottom-sheet')).toBeTruthy();
    expect(view.getByTestId('transfer-center-mobile-sheet')).toBeTruthy();
    const mobileList = view.getByTestId('transfer-center-list') as HTMLDivElement;
    expect(mobileList.style.overflowY).toBe('auto');
    expect(mobileList.style.maxHeight).toBe('480px');
    expect(view.getByText('manual.pdf')).toBeTruthy();
    expect(view.getAllByText('fileOperations.transferStatusHandedOff').length).toBeGreaterThan(0);
    expect(view.queryByText('100%')).toBeNull();
  });
});

const worker: LibraryJob = {
  id: 'job-3', spaceId: 17, spaceName: 'Library', scope: 'films', currentPath: 'films/movie.mkv',
  kind: 'thumbnail', status: 'running', failurePaths: [], discovered: 0, total: 4, completed: 2, failed: 0,
  startedAt: '2026-12-03T02:00:00Z',
};

it('opens an idle task panel and returns focus to its status-bar trigger on Escape', async () => {
  useTransferCenterStore.getState().reset();
  const user = userEvent.setup();
  const view = render(<TransferPanel isMobile={false} onCancelUpload={vi.fn()} />);
  const trigger = view.getByTestId('transfer-center-trigger');
  await user.click(trigger);
  expect(view.getByText('fileOperations.jobEmpty')).toBeTruthy();
  await user.click(view.getByRole('button', { name: 'fileOperations.closeTasks' }));
  expect(document.activeElement).toBe(trigger);
  await user.click(trigger);
  await user.keyboard('{Escape}');
  expect(view.queryByTestId('transfer-center-panel')).toBeNull();
});

it('shows active and recent server jobs across spaces, with paths and no processing buttons', () => {
  useTransferCenterStore.getState().reset();
  useTransferCenterStore.getState().setOpen(true);
  const finished: LibraryJob = { ...worker, id: 'scan-5', spaceId: 5, spaceName: 'Photos', kind: 'scan',
    currentPath: '', scope: 'spring', status: 'partial', finishedAt: '2026-12-03T02:01:00Z' };
  const view = render(<TransferPanel isMobile={false} onCancelUpload={vi.fn()}
    activity={{ spaces: [], active: [worker], recent: [finished] }} />);
  expect(view.getByText('Library / films/movie.mkv')).toBeTruthy();
  expect(view.getByText('Photos / spring')).toBeTruthy();
  expect(view.getByText('fileOperations.workerStatus.partial')).toBeTruthy();
  expect(view.queryByRole('button', { name: 'fileOperations.retrySpaceThumbnails' })).toBeNull();
  view.rerender(<TransferPanel isMobile={false} onCancelUpload={vi.fn()} activityUnavailable />);
  expect(view.queryByText('Photos / spring')).toBeNull();
  expect(view.getByText('fileOperations.jobUnavailable')).toBeTruthy();
  expect(view.queryByText('fileOperations.jobEmpty')).toBeNull();
  view.rerender(<TransferPanel isMobile={false} onCancelUpload={vi.fn()} activity={{ active: [], recent: [], spaces: [] }} />);
  expect(view.getByText('fileOperations.jobEmpty')).toBeTruthy();
});

it('shows measured thumbnail progress, discovery without a percentage, and busy before final results', () => {
  useTransferCenterStore.getState().reset();
  useTransferCenterStore.getState().setOpen(true);
  const scan: LibraryJob = { ...worker, id: 'scan', kind: 'scan', total: 0, discovered: 8 };
  const failed: LibraryJob = { ...worker, id: 'failure', status: 'failed' };
  const view = render(<TransferPanel isMobile={false} onCancelUpload={vi.fn()}
    activity={{ spaces: [], active: [{ ...worker, eta: 62 }, scan], recent: [failed] }} />);
  expect(view.getAllByText(/diagnostics.left/)).toHaveLength(1);
  expect(view.getByText(/diagnostics.minutes/)).toBeTruthy();
  const measured = view.getByRole('progressbar', { name: 'fileOperations.jobThumbnail' }) as HTMLProgressElement;
  expect(measured.value).toBe(2);
  expect(measured.max).toBe(4);
  const discovery = view.getByRole('progressbar', { name: 'fileOperations.jobScan' });
  expect(discovery.hasAttribute('value')).toBe(false);
  expect(discovery.getAttribute('aria-valuetext')).toBe('fileOperations.jobFound');
  expect(view.getByTestId('transfer-center-trigger').dataset.state).toBe('busy');
});

it('shows a failure until dismissed, then a successful result, then neutral when cleared', async () => {
  useTransferCenterStore.getState().reset();
  useTransferCenterStore.getState().setOpen(true);
  const user = userEvent.setup();
  const failed: LibraryJob = { ...worker, id: 'older', status: 'partial', finishedAt: '2026-12-04T00:04:00Z' };
  const success: LibraryJob = { ...worker, id: 'newer', status: 'completed', finishedAt: '2026-12-04T00:05:00Z' };
  const view = render(<TransferPanel isMobile={false} onCancelUpload={vi.fn()}
    activity={{ spaces: [], active: [], recent: [success, failed] }} />);
  const trigger = view.getByTestId('transfer-center-trigger');
  expect(trigger.dataset.state).toBe('failure');
  expect(trigger.getAttribute('aria-label')).toContain('fileOperations.recentTasksFailed');
  const row = view.getByText('fileOperations.workerStatus.partial').closest('article')!;
  await user.click(row.querySelector<HTMLButtonElement>('button[aria-label="fileOperations.dismissTask"]')!);
  expect(trigger.dataset.state).toBe('success');
  expect(trigger.getAttribute('aria-label')).toContain('fileOperations.recentTaskCompleted');
  await user.click(view.getByTestId('transfer-center-clear-completed'));
  expect(trigger.dataset.state).toBe('idle');
  expect(view.getByText('fileOperations.jobEmpty')).toBeTruthy();
});

it('keeps failure reasons readable without write access and retries a whole space only on request', async () => {
  useTransferCenterStore.getState().reset();
  useTransferCenterStore.getState().setOpen(true);
  const user = userEvent.setup();
  const path = '영화/겨울.mkv';
  const failed: LibraryJob = { ...worker, status: 'failed', failurePaths: [path, 'older.mov'],
    failureReasons: { [path]: 'toolMissing' }, failed: 2 };
  const activity = { spaces: [], active: [], recent: [failed, { ...failed, id: 'older' }] };
  const view = render(<TransferPanel isMobile={false} onCancelUpload={vi.fn()} activity={activity} />);
  expect(view.getAllByText('fileOperations.thumbnailFailure.toolMissing')).toHaveLength(2);
  expect(view.getAllByText('fileOperations.thumbnailFailure.unknown')).toHaveLength(2);
  expect(view.queryByText('fileOperations.retrySpaceThumbnails')).toBeNull();
  auth.user.permissions = ['file.read'];
  useSpaceStore.setState({ spaces: [{ id: 17, space_name: 'Library', can_write_files: true }] });
  view.rerender(<TransferPanel isMobile={false} onCancelUpload={vi.fn()} activity={activity} />);
  expect(view.queryByText('fileOperations.retrySpaceThumbnails')).toBeNull();
  auth.user.permissions.push('file.write');
  view.rerender(<TransferPanel isMobile={false} onCancelUpload={vi.fn()} activity={activity} />);
  const retry = view.getByRole('button', { name: 'fileOperations.retrySpaceThumbnails' });
  expect(apiFetch).not.toHaveBeenCalled();
  vi.mocked(apiFetch).mockResolvedValueOnce(new Response(null, { status: 503 })).mockResolvedValueOnce(new Response(null, { status: 204 }));
  await user.click(retry);
  expect(view.getByRole('alert').textContent).toBe('fileOperations.retrySpaceError');
  await user.click(retry);
  expect(apiFetch).toHaveBeenLastCalledWith('/api/spaces/17/jobs/retry', { method: 'POST' });
  expect(view.getByText('fileOperations.retrySpaceRequested')).toBeTruthy();
  expect(view.queryByText('fileOperations.retrySpaceThumbnails')).toBeNull();
});

it('keeps unresolved counts visible alongside progress and retires recovered scan alerts', async () => {
  useTransferCenterStore.getState().reset();
  const space = { spaceId: 17, spaceName: 'Library', revision: 1, previewRevision: 1, offline: false, unresolved: 1 };
  const failed: LibraryJob = { ...worker, id: 'scan', kind: 'scan', status: 'failed', failed: 1 };
  const view = render(<TransferPanel isMobile={false} onCancelUpload={vi.fn()}
    activity={{ spaces: [space], active: [worker], recent: [failed] }} />);
  const trigger = view.getByTestId('transfer-center-trigger');
  expect(trigger.textContent).toContain('indexing.attention');
  expect(trigger.textContent).toContain('fileOperations.jobThumbnails');
  await userEvent.click(trigger);
  expect(view.getByText('indexing.resolved')).toBeTruthy();
  view.rerender(<TransferPanel isMobile={false} onCancelUpload={vi.fn()}
    activity={{ spaces: [{ ...space, unresolved: 0 }], active: [], recent: [failed] }} />);
  expect(trigger.dataset.state).not.toBe('failure');
  expect(trigger.textContent).not.toContain('indexing.attention');
});

it.each([false, true])('pauses uploads and retries only failed archives (mobile=%s)', async (mobile: boolean) => {
  const store = useTransferCenterStore.getState();
  store.reset();
  store.upsertTransfer({ kind: 'upload', id: 'u', name: 'file', loaded: 1, total: 2, progressPercent: 50, status: 'uploading' });
  for (const id of ['a', 'b', 'c']) {
    store.upsertTransfer({ kind: 'archive', id, name: id, spaceId: 17, requestedPaths: [id], status: id === 'c' ? 'canceled' : 'failed' });
  }
  const retry = vi.fn();
  const user = userEvent.setup();
  const view = render(<TransferPanel isMobile={mobile} onCancelUpload={vi.fn()} onRetryTransfer={retry} />);
  await user.click(view.getByText('fileOperations.pauseUploads'));
  expect(useTransferCenterStore.getState().uploadsPaused).toBe(true);
  await user.click(view.getByText('fileOperations.continueUploads'));
  expect(useTransferCenterStore.getState().uploadsPaused).toBe(false);
  await user.click(view.getByText('fileOperations.retryArchives'));
  expect(retry).toHaveBeenCalledTimes(2);
  expect(retry).not.toHaveBeenCalledWith('c');
});

it('only resumes unique originals for writable destinations', async () => {
  const store = useTransferCenterStore.getState();
  store.reset();
  useSpaceStore.setState({ spaces: [{ id: 17, space_name: 'Library', can_write_files: true }] });
  for (const id of ['a', 'b', 'c', 'd', 'e', 'f']) {
    store.upsertTransfer({ kind: 'upload', id, name: id === 'c' ? 'b' : id, spaceId: id === 'f' ? 18 : 17,
      loaded: 1, total: 2, progressPercent: 50, status: 'failed', resume: { sessionId: id, lastModified: 10, targetPath: '/' } });
  }
  const retry = vi.fn();
  const user = userEvent.setup();
  const view = render(<TransferPanel isMobile={false} onCancelUpload={vi.fn()} onRetryTransfer={retry} />);
  const files = ['a', 'b', 'd', 'd', 'e', 'f'].map(name => new File(['xx'], name, { lastModified: name === 'e' ? 11 : 10 }));
  const picker = vi.spyOn(HTMLInputElement.prototype, 'click').mockImplementation(function (this: HTMLInputElement) {
    Object.defineProperty(this, 'files', { value: files });
    this.dispatchEvent(new Event('change'));
  });
  try {
    await user.click(view.getByText('fileOperations.retryUploads'));
    expect(retry).toHaveBeenCalledTimes(1);
    expect(retry).toHaveBeenCalledWith('a', files[0]);
    expect(view.getByText('fileOperations.retrySkipped')).toBeTruthy();
  } finally {
    picker.mockRestore();
  }
});

it('shows storage progress without downloading the file list and cancels only that job', async () => {
  auth.user.permissions.push('space.read');
  useTransferCenterStore.getState().setOpen(true);
  const running = { id: 'run.1', state: 'running', done: 2, total: 5 };
  const stopped = { ...running, state: 'cancelled' };
  const fetch = vi.mocked(apiFetch)
    .mockResolvedValueOnce(Response.json(running))
    .mockResolvedValueOnce(Response.json(stopped))
    .mockResolvedValueOnce(Response.json(stopped));
  const view = render(<MemoryRouter><TransferPanel isMobile={false} onCancelUpload={vi.fn()} /></MemoryRouter>);
  const stop = await view.findByText('storage.stop');
  expect(view.getByTestId('transfer-center-trigger').textContent).toContain('2 / 5');
  expect(fetch.mock.calls[0][0]).toBe('/api/library/storage?summary=1');
  await userEvent.setup().click(stop);
  expect(fetch.mock.calls[1][0]).toBe('/api/library/storage?summary=1&id=run.1');
  expect(fetch.mock.calls[1][1]?.method).toBe('DELETE');
  expect(await view.findByText(/storage.cancelled/)).toBeTruthy();
  useTransferCenterStore.getState().setOpen(false);
});
