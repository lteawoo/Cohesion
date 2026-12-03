import type { ReactNode } from 'react';
import { render } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { useTransferCenterStore } from '@/stores/transferCenterStore';
import TransferPanel from './TransferPanel';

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

const failedJobs = {
  scanning: false, offline: false, discovered: 2, pending: 0, running: 0, completed: 1, failed: 1, revision: 3,
  updatedAt: '2026-12-03T02:00:00Z', folders: [],
  failures: [{ path: 'films/movie.mkv', reason: 'thumbnailUnavailable' }],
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

it('keeps other users’ transfers private and gates failed space tasks by write access', async () => {
  useTransferCenterStore.getState().reset();
  useTransferCenterStore.getState().setOpen(true);
  const user = userEvent.setup();
  const retry = vi.fn().mockResolvedValue(undefined);
  const view = render(<TransferPanel isMobile={false} onCancelUpload={vi.fn()} jobs={failedJobs} spaceName="Library" />);
  expect(view.getByText('films/movie.mkv')).toBeTruthy();
  expect(view.queryByText('fileOperations.jobRetry')).toBeNull();
  expect(view.queryByText('fileOperations.transferStatusUploading')).toBeNull();
  view.rerender(<TransferPanel isMobile={false} onCancelUpload={vi.fn()} jobs={failedJobs} spaceName="Library" onRetryJobs={retry} />);
  await user.click(view.getByText('fileOperations.jobRetry'));
  expect(retry).toHaveBeenCalledOnce();
  view.rerender(<TransferPanel isMobile={false} onCancelUpload={vi.fn()} spaceName="Other" />);
  expect(view.queryByText('films/movie.mkv')).toBeNull();
});
