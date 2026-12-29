import { act, renderHook } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import i18n from '@/i18n';
import { setTransferAccount, useTransferCenterStore } from '@/stores/transferCenterStore';
import { useFileOperations } from './useFileOperations';

const waitFor = vi.waitFor;

const h = vi.hoisted(() => {
  const apiFetch = vi.fn();
  const apiUpload = vi.fn();
  const message = {
    error: vi.fn(),
    info: vi.fn(),
    success: vi.fn(),
    warning: vi.fn(),
  };
  const modal = {
    confirm: vi.fn(),
  };
  const fetchSpaceContents = vi.fn();
  const invalidateTree = vi.fn();
  const browseState = {
    content: [
      {
        name: 'docs',
        path: '/docs',
        isDir: true,
        size: 0,
        modTime: '2026-03-01T00:00:00.000Z',
      },
      {
        name: 'report.pdf',
        path: '/report.pdf',
        isDir: false,
        size: 128,
        modTime: '2026-03-01T00:00:00.000Z',
      },
    ],
    fetchSpaceContents,
    invalidateTree,
  };

  return {
    apiFetch,
    apiUpload,
    message,
    modal,
    browseState,
    fetchSpaceContents,
    invalidateTree,
  };
});

vi.mock('react-i18next', async (importOriginal) => ({
  ...await importOriginal<typeof import('react-i18next')>(),
  useTranslation: () => ({
    t: (key: string, values?: Record<string, string | number>) => {
      if (values?.name) {
        return `${key}:${values.name}`;
      }
      return key;
    },
  }),
}));

vi.mock('antd', async () => {
  const actual = await vi.importActual<Record<string, unknown>>('antd');
  return {
    ...actual,
    App: {
      useApp: () => ({
        message: h.message,
        modal: h.modal,
      }),
    },
  };
});

vi.mock('@/stores/browseStore', () => ({
  useBrowseStore: (selector: (state: typeof h.browseState) => unknown) => selector(h.browseState),
}));

vi.mock('@/api/client', () => ({
  apiFetch: h.apiFetch,
  apiUpload: h.apiUpload,
}));

function jsonResponse(payload: unknown, status = 200): Response {
  return new Response(JSON.stringify(payload), {
    status,
    headers: { 'Content-Type': 'application/json' },
  });
}

function createDeferred<T>() {
  let resolve!: (value: T | PromiseLike<T>) => void;
  const promise = new Promise<T>((nextResolve) => {
    resolve = nextResolve;
  });
  return { promise, resolve };
}

describe('useFileOperations transfer states', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    h.apiFetch.mockReset();
    vi.useRealTimers();
    window.sessionStorage.clear();
    useTransferCenterStore.persist.clearStorage();
    useTransferCenterStore.getState().reset();
    h.browseState.content = [
      {
        name: 'docs',
        path: '/docs',
        isDir: true,
        size: 0,
        modTime: '2026-03-01T00:00:00.000Z',
      },
      {
        name: 'report.pdf',
        path: '/report.pdf',
        isDir: false,
        size: 128,
        modTime: '2026-03-01T00:00:00.000Z',
      },
    ];
  });

  it('retries only conflicting trash IDs and ignores a late dialog close', async () => {
    h.apiFetch.mockResolvedValueOnce(jsonResponse({
      succeeded: [{ id: 1 }], failed: [{ id: 2, code: 'destination_exists' }],
    })).mockResolvedValueOnce(jsonResponse({ succeeded: [{ id: 2 }] }));
    const { result } = renderHook(() => useFileOperations('/', { id: 1 } as never));
    const pending = result.current.handleTrashRestore([1, 2]);
    await waitFor(() => expect(h.modal.confirm).toHaveBeenCalledOnce());
    const dialog = h.modal.confirm.mock.calls[0][0];
    dialog.onOk();
    dialog.afterClose();
    await pending;
    expect(h.apiFetch).toHaveBeenCalledTimes(2);
    expect(JSON.parse(h.apiFetch.mock.calls[1][1].body)).toEqual({ ids: [2], conflictPolicy: 'overwrite' });
  });

  it('dismisses a pending trash conflict without retrying after a space change', async () => {
    const destroy = vi.fn();
    h.modal.confirm.mockReturnValueOnce({ destroy });
    h.apiFetch.mockResolvedValueOnce(jsonResponse({ failed: [{ id: 2, code: 'destination_exists' }] }));
    const { result, rerender } = renderHook((id) => useFileOperations('/', { id } as never), { initialProps: 1 });
    const pending = result.current.handleTrashRestore([2]);
    await waitFor(() => expect(h.modal.confirm).toHaveBeenCalledOnce());
    rerender(2);
    await pending;
    expect(destroy).toHaveBeenCalledOnce();
    expect(h.apiFetch).toHaveBeenCalledOnce();
  });

  it('ignores conflicts received after leaving the trash view', async () => {
    const response = createDeferred<Response>();
    h.apiFetch.mockReturnValueOnce(response.promise);
    const { result, unmount } = renderHook(() => useFileOperations('/', { id: 1 } as never));
    const pending = result.current.handleTrashRestore([2]);
    unmount();
    response.resolve(jsonResponse({ failed: [{ id: 2, code: 'destination_exists' }] }));
    await pending;
    expect(h.modal.confirm).not.toHaveBeenCalled();
    expect(h.apiFetch).toHaveBeenCalledOnce();
  });

  it('expires only missing upload sessions and preserves resumable work on temporary errors', async () => {
    setTransferAccount(17);
    for (const id of ['gone', 'offline', 'live', 'done']) {
      useTransferCenterStore.getState().upsertTransfer({
        kind: 'upload', id, name: id, total: 100, loaded: 10, progressPercent: 10, spaceId: 1,
        status: 'failed', resume: { sessionId: id, targetPath: 'inbox', lastModified: 7 },
      });
    }
    h.apiFetch.mockResolvedValueOnce(jsonResponse({ id: 'done', status: 'uploaded' }))
      .mockResolvedValueOnce(jsonResponse({ id: 'live', status: 'active', offset: 10 }))
      .mockResolvedValueOnce(jsonResponse({}, 503)).mockResolvedValueOnce(jsonResponse({}, 404));
    renderHook(() => useFileOperations('/', { id: 1 } as never));
    const item = (id: string) => useTransferCenterStore.getState().transfers.find(row => row.id === id);
    await waitFor(() => expect(item('gone')).toMatchObject({ status: 'expired', resume: undefined }));
    expect(item('done')).toMatchObject({ status: 'completed', resume: undefined, loaded: 100 });
    for (const id of ['live', 'offline']) expect(item(id)).toMatchObject({ status: 'failed', resume: { sessionId: id } });
  });

  it('ignores delayed session expiry after the upload changes', async () => {
    const { upsertTransfer } = useTransferCenterStore.getState();
    const item = { kind: 'upload' as const, id: 'old', name: 'report', total: 9, loaded: 3,
      progressPercent: 33, spaceId: 1, resume: { sessionId: 'previous', targetPath: '', lastModified: 1 } };
    upsertTransfer({ ...item, status: 'failed' });
    const lookup = createDeferred<Response>();
    h.apiFetch.mockImplementationOnce(() => lookup.promise);
    renderHook(() => useFileOperations('/', { id: 1 } as never));
    expect(h.apiFetch).toHaveBeenCalledTimes(1);
    act(() => upsertTransfer({ ...item, status: 'uploading' }));
    await act(async () => lookup.resolve(jsonResponse({}, 404)));
    expect(useTransferCenterStore.getState().transfers[0].status).toBe('uploading');
  });

  it.each(['quick', 'slow', 'failed', 'manual', 'batch'] as const)('respects %s upload panel behavior', async (mode: string) => {
    h.apiUpload.mockReset();
    vi.useFakeTimers();
    try {
      const pending = createDeferred<Response>();
      h.apiUpload.mockImplementationOnce(() => pending.promise)
        .mockImplementationOnce(() => Promise.resolve(jsonResponse({ status: 'uploaded' })));
      const { result } = renderHook(() => useFileOperations('/', { id: 1 } as never));
      const store = useTransferCenterStore.getState;
      const files = [new File(['abc'], 'one.txt')];
      if (mode === 'batch') files.push(new File(['xyz'], 'two.txt'));
      let done!: Promise<void>;
      act(() => { done = result.current.handleFileUpload(files, '/'); });
      expect(store().isOpen).toBe(mode === 'batch');
      if (mode === 'manual') act(() => { store().toggleOpen(); store().setOpen(false); });
      if (mode === 'slow' || mode === 'manual') {
        act(() => { vi.advanceTimersByTime(1100); });
        expect(store().isOpen).toBe(mode === 'slow');
      }
      await act(async () => {
        pending.resolve(jsonResponse({}, mode === 'failed' || mode === 'manual' ? 403 : 200));
        await done;
        vi.advanceTimersByTime(1500);
      });
      expect(store().isOpen).toBe(['failed', 'slow', 'batch'].includes(mode));
      expect(store().transfers).toHaveLength(files.length);
    } finally {
      h.apiUpload.mockReset();
      vi.useRealTimers();
    }
  });

  it('uses the newly selected space for a queued small upload', async () => {
    const first = createDeferred<Response>();
    const second = createDeferred<Response>();
    h.apiUpload.mockImplementationOnce(() => first.promise)
      .mockImplementationOnce(() => second.promise)
      .mockImplementation(() => Promise.resolve(jsonResponse({ status: 'uploaded' })));
    const { result, rerender } = renderHook(({ id }) => useFileOperations('/', { id } as never), { initialProps: { id: 1 } });
    let firstUpload!: Promise<void>;
    let secondUpload!: Promise<void>;
    let thirdUpload!: Promise<void>;
    act(() => {
      firstUpload = result.current.handleFileUpload([new File(['1'], 'a.txt')], '/');
      secondUpload = result.current.handleFileUpload([new File(['2'], 'b.txt')], '/');
    });
    rerender({ id: 2 });
    act(() => { thirdUpload = result.current.handleFileUpload([new File(['3'], 'c.txt')], '/'); });
    expect(h.apiUpload).toHaveBeenCalledTimes(2);
    await act(async () => {
      first.resolve(jsonResponse({ status: 'uploaded' }));
      second.resolve(jsonResponse({ status: 'uploaded' }));
      await Promise.all([firstUpload, secondUpload, thirdUpload]);
    });
    expect(h.apiUpload.mock.calls[2][0]).toEqual('/api/spaces/2/files/upload');
  });

  it('marks archive preparation failed when network goes offline', async () => {
    h.apiFetch.mockRejectedValueOnce(new TypeError('Network unavailable'));
    const { result } = renderHook(() => useFileOperations('/', { id: 1 } as never));
    await act(() => result.current.handleBulkDownload(['/docs']));
    expect(result.current.transfers[0].status).toEqual('failed');
  });

  it('honors cancellation after leaving and returning to the explorer', async () => {
    const upload = createDeferred<Response>();
    h.apiUpload.mockImplementationOnce(() => upload.promise);
    const first = renderHook(() => useFileOperations('/', { id: 1 } as never));
    let ongoing!: Promise<void>;
    act(() => { ongoing = first.result.current.handleFileUpload([new File(['1'], 'a.txt')], '/'); });
    const id = first.result.current.transfers[0].id;
    first.unmount();
    const next = renderHook(() => useFileOperations('/', { id: 1 } as never));
    act(() => next.result.current.cancelUpload(id));
    const observed = h.apiUpload.mock.calls[0][2].signal.aborted;
    await act(async () => {
      upload.resolve(jsonResponse({ status:'uploaded' }));
      await ongoing;
    });
    expect(observed).toEqual(true);
  });

  it('stops previous account uploads and ignores late completion', async () => {
    setTransferAccount(17);
    const upload = createDeferred<Response>();
    h.apiUpload.mockImplementationOnce(() => upload.promise);
    const hook = renderHook(() => useFileOperations('/', { id: 1 } as never));
    let ongoing!: Promise<void>;
    act(() => { ongoing = hook.result.current.handleFileUpload([new File(['1'], 'previous.txt')], '/'); });
    act(() => setTransferAccount(24));
    expect(h.apiUpload.mock.calls[0][2].signal.aborted).toBe(true);
    await act(async () => {
      upload.resolve(jsonResponse({ status: 'uploaded' }));
      await ongoing;
    });
    expect(useTransferCenterStore.getState().transfers).toEqual([]);
    expect(h.message.success).not.toHaveBeenCalled();
  });

  it('recovers an ownerless legacy upload only after the server confirms the session', async () => {
    const legacy = { id: 'transfer-1', kind: 'upload', name: 'report.zip', total: 100, loaded: 12,
      progressPercent: 12, status: 'uploading', updatedAt: 1, spaceId: 1,
      resume: { sessionId: 'session-1', targetPath: 'inbox', lastModified: 7 } };
    window.sessionStorage.setItem('cohesion-transfer-center-v1', JSON.stringify({ state: { transfers: [legacy] }, version: 0 }));
    await useTransferCenterStore.persist.rehydrate();
    expect(useTransferCenterStore.getState().transfers).toEqual([]);
    setTransferAccount(17);
    const lookup = createDeferred<Response>();
    h.apiFetch.mockImplementationOnce(() => lookup.promise);
    renderHook(() => useFileOperations('/', { id: 1 } as never));
    expect(useTransferCenterStore.getState().transfers).toEqual([]);
    await act(async () => lookup.resolve(jsonResponse({ id: 'session-1', status: 'active', offset: 27 })));
    expect(useTransferCenterStore.getState().transfers[0]).toMatchObject({ id: legacy.id, loaded: 27, status: 'failed', resume: legacy.resume });
    expect(useTransferCenterStore.getState().pendingLegacy).toEqual([]);
  });

  it('resumes a reselected large file from the server offset in the original space', async () => {
    const chunk = 4 * 1024 * 1024;
    const file = new File([new Uint8Array(chunk * 2 + 7)], 'large.bin', { lastModified: 1234 });
    const active = (offset: number) => jsonResponse({ id: 'session-1', status: 'active', offset });
    h.apiFetch.mockResolvedValueOnce(active(0)).mockResolvedValueOnce(active(chunk))
      .mockRejectedValueOnce(new TypeError('offline'))
      .mockRejectedValueOnce(new TypeError('offline'))
      .mockRejectedValueOnce(new TypeError('offline'))
      .mockRejectedValueOnce(new TypeError('offline'));
    const initial = renderHook(() => useFileOperations('/', { id: 1 } as never));
    vi.useFakeTimers();
    try {
      await act(async () => {
        const upload = initial.result.current.handleFileUpload([file], '/reports');
        await vi.advanceTimersByTimeAsync(3500);
        await upload;
      });
    } finally {
      vi.useRealTimers();
    }
    const [item] = useTransferCenterStore.getState().transfers;
    expect(item).toMatchObject({ status: 'failed', loaded: chunk, resume: { sessionId: 'session-1', targetPath: 'reports' } });
    initial.unmount();

    const next = renderHook(() => useFileOperations('/', { id: 2 } as never));
    const click = vi.spyOn(HTMLInputElement.prototype, 'click').mockImplementation(() => {});
    try {
      act(() => next.result.current.retryTransfer(item.id));
      const input = click.mock.contexts[0] as HTMLInputElement;
      Object.defineProperty(input, 'files', { configurable: true, value: [new File(['wrong'], file.name)] });
      await act(async () => { input.dispatchEvent(new Event('change')); });
      expect(h.message.warning).toHaveBeenCalledWith('fileOperations.resumeFileMismatch');
      expect(h.apiFetch).toHaveBeenCalledTimes(6);

      h.apiFetch.mockResolvedValueOnce(active(chunk * 2)).mockResolvedValueOnce(active(file.size))
        .mockResolvedValueOnce(jsonResponse({ status: 'uploaded', filename: file.name }));
      Object.defineProperty(input, 'files', { value: [file] });
      await act(async () => { input.dispatchEvent(new Event('change')); });
      await waitFor(() => expect(useTransferCenterStore.getState().transfers[0]).toMatchObject({ status: 'completed', spaceId: 1 }));
      const [, patch] = h.apiFetch.mock.calls[7];
      expect(h.apiFetch.mock.calls[7][0]).toBe('/api/spaces/1/files/upload-sessions?id=session-1');
      expect(patch.headers['Upload-Offset']).toBe(String(chunk * 2));
      expect(patch.body.size).toBe(7);
    } finally {
      click.mockRestore();
    }
  });

  it('tracks upload progress and keeps canceled uploads visible', async () => {
    h.apiUpload.mockImplementation(async (_url: string, _init: RequestInit, options?: { onUploadProgress?: (loaded: number, total: number) => void; signal?: AbortSignal }) => {
      options?.onUploadProgress?.(32, 64);
      await new Promise<never>((_resolve, reject) => {
        options?.signal?.addEventListener(
          'abort',
          () => reject(new DOMException('The operation was aborted.', 'AbortError')),
          { once: true }
        );
      });
      return jsonResponse({});
    });

    const { result } = renderHook(() => useFileOperations('/', { id: 1, name: 'Workspace' } as never));
    act(() => {
      void result.current.handleFileUpload([new File(['x'.repeat(64)], 'large.bin')], '/');
    });

    await waitFor(() => {
      expect(result.current.transfers[0]).toMatchObject({
        kind: 'upload',
        name: 'large.bin',
        status: 'uploading',
        progressPercent: 50,
      });
    });

    act(() => {
      result.current.cancelUpload(result.current.transfers[0].id);
    });

    await waitFor(() => {
      expect(result.current.transfers[0]).toMatchObject({
        kind: 'upload',
        name: 'large.bin',
        status: 'canceled',
        message: 'fileOperations.transferCanceled',
      });
    });
    expect(h.message.info).toHaveBeenCalled();
  });

  it('keeps completed uploads visible in session history', async () => {
    h.apiUpload.mockResolvedValueOnce(jsonResponse({
      filename: 'large.bin',
      status: 'uploaded',
    }));

    const { result } = renderHook(() => useFileOperations('/', { id: 1, name: 'Workspace' } as never));

    await act(async () => {
      await result.current.handleFileUpload([new File(['x'.repeat(64)], 'large.bin')], '/');
    });

    expect(result.current.transfers[0]).toMatchObject({
      kind: 'upload',
      name: 'large.bin',
      status: 'completed',
      progressPercent: 100,
    });
  });

  it('queues excess upload batches and lets queued uploads be canceled before execution', async () => {
    const uploadResponses = [
      createDeferred<Response>(),
      createDeferred<Response>(),
      createDeferred<Response>(),
    ];
    let uploadCallIndex = 0;
    h.apiUpload.mockImplementation(() => uploadResponses[uploadCallIndex++].promise);

    const { result } = renderHook(() => useFileOperations('/', { id: 1, name: 'Workspace' } as never));

    let firstPromise!: Promise<void>;
    let secondPromise!: Promise<void>;
    let thirdPromise!: Promise<void>;

    act(() => {
      firstPromise = result.current.handleFileUpload([new File(['1'], 'first.bin')], '/');
      secondPromise = result.current.handleFileUpload([new File(['2'], 'second.bin')], '/');
      thirdPromise = result.current.handleFileUpload([new File(['3'], 'third.bin')], '/');
    });

    await waitFor(() => {
      expect(h.apiUpload).toHaveBeenCalledTimes(2);
      expect(result.current.transfers.find((transfer) => transfer.name === 'third.bin')).toMatchObject({
        kind: 'upload',
        status: 'queued',
      });
    });

    act(() => {
      const queuedTransfer = result.current.transfers.find((transfer) => transfer.name === 'third.bin');
      if (!queuedTransfer) {
        throw new Error('third upload transfer not found');
      }
      result.current.cancelUpload(queuedTransfer.id);
    });

    await waitFor(() => {
      expect(result.current.transfers.find((transfer) => transfer.name === 'third.bin')).toMatchObject({
        kind: 'upload',
        status: 'canceled',
        message: 'fileOperations.transferCanceled',
      });
    });
    expect(h.apiUpload).toHaveBeenCalledTimes(2);

    await act(async () => {
      uploadResponses[0].resolve(jsonResponse({ filename: 'first.bin', status: 'uploaded' }));
      uploadResponses[1].resolve(jsonResponse({ filename: 'second.bin', status: 'uploaded' }));
      await Promise.all([firstPromise, secondPromise, thirdPromise]);
    });

    expect(h.apiUpload).toHaveBeenCalledTimes(2);
  });

  it('polls archive preparation until browser handoff and keeps the transfer entry visible', async () => {
    const setTimeoutSpy = vi.spyOn(window, 'setTimeout').mockImplementation((handler: TimerHandler) => {
      if (typeof handler === 'function') {
        handler();
      }
      return 0 as unknown as number;
    });
    const clickSpy = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => undefined);
    h.apiFetch
      .mockResolvedValueOnce(jsonResponse({
        jobId: 'archive-1',
        status: 'queued',
        fileName: 'docs.zip',
        totalItems: 0,
        processedItems: 0,
        totalSourceBytes: 0,
        processedSourceBytes: 0,
      }, 202))
      .mockResolvedValueOnce(jsonResponse({
        jobId: 'archive-1',
        status: 'running',
        fileName: 'docs.zip',
        totalItems: 4,
        processedItems: 2,
        totalSourceBytes: 400,
        processedSourceBytes: 200,
      }))
      .mockResolvedValueOnce(jsonResponse({
        jobId: 'archive-1',
        status: 'ready',
        fileName: 'docs.zip',
        totalItems: 4,
        processedItems: 4,
        totalSourceBytes: 400,
        processedSourceBytes: 400,
        artifactSize: 240,
      }))
      .mockResolvedValueOnce(jsonResponse({
        downloadUrl: '/api/downloads/archive-1',
        fileName: 'docs.zip',
      }));

    const { result } = renderHook(() => useFileOperations('/', { id: 1, name: 'Workspace' } as never));

    await act(async () => {
      await result.current.handleBulkDownload(['/docs']);
    });

    expect(h.apiFetch).toHaveBeenNthCalledWith(
      1,
      '/api/spaces/1/files/archive-downloads',
      expect.objectContaining({ method: 'POST' })
    );
    expect(result.current.transfers[0]).toMatchObject({
      kind: 'archive',
      name: 'docs.zip',
      status: 'handed_off',
      processedItems: 4,
      totalItems: 4,
    });
    expect(clickSpy).toHaveBeenCalledTimes(1);
    expect(h.message.success).toHaveBeenCalledWith('fileOperations.archiveReady:docs.zip');
    clickSpy.mockRestore();
    setTimeoutSpy.mockRestore();
  });

  it('records direct single-file downloads as handed off to the browser', async () => {
    const clickSpy = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => undefined);
    h.apiFetch.mockResolvedValueOnce(jsonResponse({
      downloadUrl: '/api/downloads/report',
      fileName: 'report.pdf',
    }));

    const { result } = renderHook(() => useFileOperations('/', { id: 1, name: 'Workspace' } as never));

    await act(async () => {
      await result.current.handleBulkDownload(['/report.pdf']);
    });

    expect(result.current.transfers[0]).toMatchObject({
      kind: 'download',
      name: 'report.pdf',
      status: 'handed_off',
    });
    expect(h.apiFetch).toHaveBeenCalledTimes(1);
    expect(clickSpy).toHaveBeenCalledTimes(1);
    clickSpy.mockRestore();
  });

  it('routes collection downloads by source, including folder archives without an active space', async () => {
    h.apiFetch.mockImplementation(async () => jsonResponse({ error: 'Offline' }, 503));
    const { result } = renderHook(() => useFileOperations(''));
    await act(async () => {
      await result.current.handleCollectionDownload([
        { spaceId: 7, path: 'docs', name: 'docs', isDir: true },
        { spaceId: 8, path: 'report.pdf', name: 'report.pdf' },
        { spaceId: 9, path: 'report.pdf', name: 'report.pdf' },
        { spaceId: 9, path: 'notes.txt', name: 'notes.txt' },
      ]);
    });
    expect(h.apiFetch).toHaveBeenCalledTimes(3);
    for (const [url, body] of [
      ['/api/spaces/7/files/archive-downloads', { paths: ['docs'] }],
      ['/api/spaces/8/files/download-ticket', { path: 'report.pdf' }],
      ['/api/spaces/9/files/archive-downloads', { paths: ['report.pdf', 'notes.txt'] }],
    ]) {
      expect(h.apiFetch).toHaveBeenCalledWith(url, expect.objectContaining({ method: 'POST', body: JSON.stringify(body) }));
    }
    expect(result.current.transfers).toHaveLength(3);
  });

  it('uses the file space for the download ticket and records a denial in that space', async () => {
    h.apiFetch.mockResolvedValueOnce(jsonResponse({ error: 'Permission denied' }, 403));
    const { result } = renderHook(() => useFileOperations('/', { id: 1, name: 'Workspace' } as never));

    await act(async () => {
      await result.current.handleFileDownload(7, { name: 'report.pdf', path: 'docs/report.pdf' });
    });

    expect(h.apiFetch).toHaveBeenCalledExactlyOnceWith(
      '/api/spaces/7/files/download-ticket',
      expect.objectContaining({ method: 'POST', body: JSON.stringify({ path: 'docs/report.pdf' }) }),
    );
    expect(result.current.transfers[0]).toMatchObject({
      kind: 'download',
      name: 'report.pdf',
      spaceId: 7,
      status: 'failed',
    });
  });

  it('creates a running transfer row while a direct download ticket request is pending', async () => {
    const pendingTicket = createDeferred<Response>();
    h.apiFetch.mockReturnValueOnce(pendingTicket.promise);
    const { result } = renderHook(() => useFileOperations('/', { id: 1, name: 'Workspace' } as never));

    act(() => {
      void result.current.handleBulkDownload(['/report.pdf']);
    });

    await waitFor(() => {
      expect(result.current.transfers[0]).toMatchObject({
        kind: 'download',
        name: 'report.pdf',
        status: 'running',
      });
    });

    await act(async () => {
      pendingTicket.resolve(jsonResponse({
        downloadUrl: '/api/downloads/report',
        fileName: 'report.pdf',
      }));
    });

    await waitFor(() => {
      expect(result.current.transfers[0]).toMatchObject({
        kind: 'download',
        name: 'report.pdf',
        status: 'handed_off',
      });
    });
  });

  it('allows pending direct downloads to be canceled before browser handoff', async () => {
    h.apiFetch.mockImplementationOnce(async (_url: string, init?: RequestInit) => {
      await new Promise<never>((_resolve, reject) => {
        init?.signal?.addEventListener(
          'abort',
          () => reject(new DOMException('The operation was aborted.', 'AbortError')),
          { once: true }
        );
      });
      return jsonResponse({});
    });
    const { result } = renderHook(() => useFileOperations('/', { id: 1, name: 'Workspace' } as never));

    act(() => {
      void result.current.handleBulkDownload(['/report.pdf']);
    });

    await waitFor(() => {
      expect(result.current.transfers[0]).toMatchObject({
        kind: 'download',
        status: 'running',
      });
    });

    act(() => {
      result.current.cancelUpload(result.current.transfers[0].id);
    });

    await waitFor(() => {
      expect(result.current.transfers[0]).toMatchObject({
        kind: 'download',
        name: 'report.pdf',
        status: 'canceled',
        message: 'fileOperations.transferCanceled',
      });
    });
    expect(h.message.error).not.toHaveBeenCalled();
  });

  it('marks direct single-file downloads as failed when the ticket request rejects', async () => {
    h.apiFetch.mockRejectedValueOnce(new Error('network down'));

    const { result } = renderHook(() => useFileOperations('/', { id: 1, name: 'Workspace' } as never));

    await act(async () => {
      await result.current.handleBulkDownload(['/report.pdf']);
    });

    await waitFor(() => {
      expect(result.current.transfers[0]).toMatchObject({
        kind: 'download',
        name: 'report.pdf',
        status: 'failed',
        message: 'network down',
      });
    });
    expect(h.message.error).toHaveBeenCalledWith('network down');
  });

  it('marks persisted uploads as interrupted after reload hydration', async () => {
    vi.spyOn(window.performance, 'getEntriesByType').mockImplementation((entryType: string) => (
      entryType === 'navigation' ? [{ type: 'reload' } as PerformanceNavigationTiming] : []
    ));
    useTransferCenterStore.getState().upsertTransfer({
      id: 'upload-1',
      kind: 'upload',
      name: 'resume.bin',
      status: 'uploading',
      loaded: 32,
      total: 64,
      progressPercent: 50,
      spaceId: 1,
      updatedAt: 1,
    });

    const { result } = renderHook(() => useFileOperations('/', { id: 1, name: 'Workspace' } as never));

    await waitFor(() => {
      expect(result.current.transfers[0]).toMatchObject({
        id: 'upload-1',
        status: 'failed',
        message: 'fileOperations.transferInterruptedOnReload',
      });
    });
  });

  it('marks persisted queued uploads as interrupted after reload hydration', async () => {
    vi.spyOn(window.performance, 'getEntriesByType').mockImplementation((entryType: string) => (
      entryType === 'navigation' ? [{ type: 'reload' } as PerformanceNavigationTiming] : []
    ));
    useTransferCenterStore.getState().upsertTransfer({
      id: 'upload-queued',
      kind: 'upload',
      name: 'queued.bin',
      status: 'queued',
      loaded: 0,
      total: 64,
      progressPercent: 0,
      spaceId: 1,
      updatedAt: 1,
    });

    const { result } = renderHook(() => useFileOperations('/', { id: 1, name: 'Workspace' } as never));

    await waitFor(() => {
      expect(result.current.transfers[0]).toMatchObject({
        id: 'upload-queued',
        status: 'failed',
        message: 'fileOperations.transferInterruptedOnReload',
      });
    });
  });

  it('reattaches persisted archive jobs after reload hydration', async () => {
    vi.spyOn(window.performance, 'getEntriesByType').mockImplementation((entryType: string) => (
      entryType === 'navigation' ? [{ type: 'reload' } as PerformanceNavigationTiming] : []
    ));
    const clickSpy = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => undefined);

    useTransferCenterStore.getState().upsertTransfer({
      id: 'archive-restore',
      kind: 'archive',
      name: 'docs.zip',
      status: 'running',
      jobId: 'job-restore',
      spaceId: 1,
      processedItems: 1,
      totalItems: 4,
      processedSourceBytes: 100,
      totalSourceBytes: 400,
      updatedAt: 2,
    });

    h.apiFetch
      .mockResolvedValueOnce(jsonResponse({
        jobId: 'job-restore',
        status: 'ready',
        fileName: 'docs.zip',
        totalItems: 4,
        processedItems: 4,
        totalSourceBytes: 400,
        processedSourceBytes: 400,
      }))
      .mockResolvedValueOnce(jsonResponse({
        downloadUrl: '/api/downloads/archive-restore',
        fileName: 'docs.zip',
      }));

    const { result } = renderHook(() => useFileOperations('/', { id: 1, name: 'Workspace' } as never));

    await waitFor(() => {
      expect(result.current.transfers[0]).toMatchObject({
        id: 'archive-restore',
        kind: 'archive',
        status: 'handed_off',
      });
    });
    expect(clickSpy).toHaveBeenCalledTimes(1);
    clickSpy.mockRestore();
  });

  it('surfaces archive preparation failures in transfer state', async () => {
    const setTimeoutSpy = vi.spyOn(window, 'setTimeout').mockImplementation((handler: TimerHandler) => {
      if (typeof handler === 'function') {
        handler();
      }
      return 0 as unknown as number;
    });
    h.apiFetch
      .mockResolvedValueOnce(jsonResponse({
        jobId: 'archive-2',
        status: 'queued',
        fileName: 'docs.zip',
      }, 202))
      .mockResolvedValueOnce(jsonResponse({
        jobId: 'archive-2',
        status: 'failed',
        fileName: 'docs.zip',
        failureReason: 'archive failed',
      }));

    const { result } = renderHook(() => useFileOperations('/', { id: 1, name: 'Workspace' } as never));

    await act(async () => {
      await result.current.handleBulkDownload(['/docs']);
    });

    expect(result.current.transfers[0]).toMatchObject({
      kind: 'archive',
      name: 'docs.zip',
      status: 'failed',
      message: 'archive failed',
    });
    expect(h.message.error).toHaveBeenCalledWith('archive failed');
    setTimeoutSpy.mockRestore();
  });

  it('cancels a running archive job without letting stale polling revive the transfer', async () => {
    const originalSetTimeout = window.setTimeout.bind(window);
    const setTimeoutSpy = vi.spyOn(window, 'setTimeout').mockImplementation((handler: TimerHandler, timeout?: number) => {
      if (timeout === 800 && typeof handler === 'function') {
        handler();
        return 0 as unknown as number;
      }
      return originalSetTimeout(handler, timeout);
    });
    const clickSpy = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => undefined);
    const statusPoll = createDeferred<Response>();
    const apiCalls: Array<{ url: string; method: string; body?: string }> = [];

    h.apiFetch.mockImplementation((url: string, init?: RequestInit) => {
      apiCalls.push({
        url,
        method: init?.method ?? 'GET',
        body: typeof init?.body === 'string' ? init.body : undefined,
      });

      if (url === '/api/spaces/1/files/archive-downloads' && init?.method === 'POST') {
        return Promise.resolve(jsonResponse({
          jobId: 'archive-cancel-1',
          status: 'queued',
          fileName: 'docs.zip',
          totalItems: 4,
          processedItems: 0,
          totalSourceBytes: 400,
          processedSourceBytes: 0,
        }, 202));
      }

      if (url === '/api/spaces/1/files/archive-downloads?jobId=archive-cancel-1') {
        if (init?.method === 'DELETE') {
          return Promise.resolve(jsonResponse({
            jobId: 'archive-cancel-1',
            status: 'canceled',
            fileName: 'docs.zip',
            totalItems: 4,
            processedItems: 1,
            totalSourceBytes: 400,
            processedSourceBytes: 100,
            failureReason: 'archive canceled',
          }));
        }
        return statusPoll.promise;
      }

      throw new Error(`Unexpected apiFetch call: ${init?.method ?? 'GET'} ${url}`);
    });

    const { result } = renderHook(() => useFileOperations('/', { id: 1, name: 'Workspace' } as never));

    let archivePromise!: Promise<void>;
    act(() => {
      archivePromise = result.current.handleBulkDownload(['/docs']);
    });

    await waitFor(() => {
      expect(result.current.transfers[0]).toMatchObject({
        kind: 'archive',
        name: 'docs.zip',
        status: 'queued',
        jobId: 'archive-cancel-1',
      });
    });

    act(() => {
      result.current.cancelUpload(result.current.transfers[0].id);
    });

    await waitFor(() => {
      expect(result.current.transfers[0]).toMatchObject({
        kind: 'archive',
        status: 'canceled',
        message: 'fileOperations.transferCanceled',
      });
    });

    await act(async () => {
      statusPoll.resolve(jsonResponse({
        jobId: 'archive-cancel-1',
        status: 'ready',
        fileName: 'docs.zip',
        totalItems: 4,
        processedItems: 4,
        totalSourceBytes: 400,
        processedSourceBytes: 400,
      }));
      await archivePromise;
    });

    expect(result.current.transfers[0]).toMatchObject({
      kind: 'archive',
      status: 'canceled',
      message: 'fileOperations.transferCanceled',
    });
    expect(
      apiCalls.some(({ url }) => url === '/api/spaces/1/files/archive-download-ticket')
    ).toBe(false);
    expect(clickSpy).not.toHaveBeenCalled();

    clickSpy.mockRestore();
    setTimeoutSpy.mockRestore();
  });

  it('keeps canceled archive rows intact when a late poll returns an error response', async () => {
    const originalSetTimeout = window.setTimeout.bind(window);
    const setTimeoutSpy = vi.spyOn(window, 'setTimeout').mockImplementation((handler: TimerHandler, timeout?: number) => {
      if (timeout === 800 && typeof handler === 'function') {
        handler();
        return 0 as unknown as number;
      }
      return originalSetTimeout(handler, timeout);
    });
    const lateStatusResponse = createDeferred<Response>();

    h.apiFetch.mockImplementation((url: string, init?: RequestInit) => {
      if (url === '/api/spaces/1/files/archive-downloads' && init?.method === 'POST') {
        return Promise.resolve(jsonResponse({
          jobId: 'archive-cancel-2',
          status: 'queued',
          fileName: 'docs.zip',
        }, 202));
      }

      if (url === '/api/spaces/1/files/archive-downloads?jobId=archive-cancel-2') {
        if (init?.method === 'DELETE') {
          return Promise.resolve(jsonResponse({
            jobId: 'archive-cancel-2',
            status: 'canceled',
            fileName: 'docs.zip',
            failureReason: 'archive canceled',
          }));
        }
        return lateStatusResponse.promise;
      }

      throw new Error(`Unexpected apiFetch call: ${init?.method ?? 'GET'} ${url}`);
    });

    const { result } = renderHook(() => useFileOperations('/', { id: 1, name: 'Workspace' } as never));

    let archivePromise!: Promise<void>;
    act(() => {
      archivePromise = result.current.handleBulkDownload(['/docs']);
    });

    await waitFor(() => {
      expect(result.current.transfers[0]).toMatchObject({
        kind: 'archive',
        status: 'queued',
        jobId: 'archive-cancel-2',
      });
    });

    act(() => {
      result.current.cancelUpload(result.current.transfers[0].id);
    });

    await waitFor(() => {
      expect(result.current.transfers[0]).toMatchObject({
        kind: 'archive',
        status: 'canceled',
        message: 'fileOperations.transferCanceled',
      });
    });

    await act(async () => {
      lateStatusResponse.resolve(new Response(JSON.stringify({ message: 'gone' }), { status: 410 }));
      await archivePromise;
    });

    expect(result.current.transfers[0]).toMatchObject({
      kind: 'archive',
      status: 'canceled',
      message: 'fileOperations.transferCanceled',
    });
    expect(h.message.warning).not.toHaveBeenCalledWith('gone');
    setTimeoutSpy.mockRestore();
  });

  it('retries terminal archive rows with preserved requested paths', async () => {
    const clickSpy = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => undefined);
    const apiCalls: Array<{ url: string; method: string; body?: string }> = [];
    h.apiFetch.mockImplementation((url: string, init?: RequestInit) => {
      apiCalls.push({
        url,
        method: init?.method ?? 'GET',
        body: typeof init?.body === 'string' ? init.body : undefined,
      });

      if (url === '/api/spaces/1/files/archive-downloads' && init?.method === 'POST') {
        return Promise.resolve(jsonResponse({
          jobId: 'archive-retry-1',
          status: 'ready',
          fileName: 'docs.zip',
          totalItems: 4,
          processedItems: 4,
          totalSourceBytes: 400,
          processedSourceBytes: 400,
          artifactSize: 240,
        }, 202));
      }

      if (url === '/api/spaces/1/files/archive-download-ticket' && init?.method === 'POST') {
        return Promise.resolve(jsonResponse({
          downloadUrl: '/api/downloads/archive-retry-1',
          fileName: 'docs.zip',
        }));
      }

      throw new Error(`Unexpected apiFetch call: ${init?.method ?? 'GET'} ${url}`);
    });

    useTransferCenterStore.getState().upsertTransfer({
      id: 'archive-failed-1',
      kind: 'archive',
      name: 'docs.zip',
      status: 'failed',
      spaceId: 1,
      requestedPaths: ['docs'],
      processedItems: 1,
      totalItems: 4,
      processedSourceBytes: 100,
      totalSourceBytes: 400,
      message: 'archive failed',
      updatedAt: 9,
    });

    const { result } = renderHook(() => useFileOperations('/', { id: 1, name: 'Workspace' } as never));

    act(() => {
      result.current.retryTransfer('archive-failed-1');
    });

    await waitFor(() => {
      expect(result.current.transfers[0]).toMatchObject({
        id: 'archive-failed-1',
        kind: 'archive',
        name: 'docs.zip',
        status: 'handed_off',
        requestedPaths: ['docs'],
        jobId: 'archive-retry-1',
      });
    });

    expect(apiCalls).toContainEqual({
      url: '/api/spaces/1/files/archive-downloads',
      method: 'POST',
      body: JSON.stringify({ paths: ['docs'] }),
    });
    expect(apiCalls).toContainEqual({
      url: '/api/spaces/1/files/archive-download-ticket',
      method: 'POST',
      body: JSON.stringify({ jobId: 'archive-retry-1' }),
    });
    expect(clickSpy).toHaveBeenCalledTimes(1);

    clickSpy.mockRestore();
  });

  it('queues excess archive preparations and lets queued archive work be canceled before execution', async () => {
    h.browseState.content = [
      {
        name: 'docs',
        path: '/docs',
        isDir: true,
        size: 0,
        modTime: '2026-03-01T00:00:00.000Z',
      },
      {
        name: 'media',
        path: '/media',
        isDir: true,
        size: 0,
        modTime: '2026-03-01T00:00:00.000Z',
      },
      {
        name: 'backup',
        path: '/backup',
        isDir: true,
        size: 0,
        modTime: '2026-03-01T00:00:00.000Z',
      },
    ];
    const archiveResponses = [
      createDeferred<Response>(),
      createDeferred<Response>(),
      createDeferred<Response>(),
    ];
    let archiveCallIndex = 0;
    h.apiFetch.mockImplementation((url: string) => {
      if (url === '/api/spaces/1/files/archive-downloads') {
        return archiveResponses[archiveCallIndex++].promise;
      }
      throw new Error(`Unexpected apiFetch call: ${url}`);
    });

    const { result } = renderHook(() => useFileOperations('/', { id: 1, name: 'Workspace' } as never));

    let firstPromise!: Promise<void>;
    let secondPromise!: Promise<void>;
    let thirdPromise!: Promise<void>;

    act(() => {
      firstPromise = result.current.handleBulkDownload(['/docs']);
      secondPromise = result.current.handleBulkDownload(['/media']);
      thirdPromise = result.current.handleBulkDownload(['/backup']);
    });

    await waitFor(() => {
      expect(archiveCallIndex).toBe(2);
      expect(result.current.transfers.find((transfer) => transfer.name === 'backup.zip')).toMatchObject({
        kind: 'archive',
        status: 'queued',
      });
    });

    act(() => {
      const queuedTransfer = result.current.transfers.find((transfer) => transfer.name === 'backup.zip');
      if (!queuedTransfer) {
        throw new Error('queued archive transfer not found');
      }
      result.current.cancelUpload(queuedTransfer.id);
    });

    await waitFor(() => {
      expect(result.current.transfers.find((transfer) => transfer.name === 'backup.zip')).toMatchObject({
        kind: 'archive',
        status: 'canceled',
        message: 'fileOperations.transferCanceled',
      });
    });
    expect(archiveCallIndex).toBe(2);

    await act(async () => {
      archiveResponses[0].resolve(jsonResponse({ message: 'archive failed' }, 500));
      archiveResponses[1].resolve(jsonResponse({ message: 'archive failed' }, 500));
      await Promise.all([firstPromise, secondPromise, thirdPromise]);
    });

    expect(archiveCallIndex).toBe(2);
  });

  it.each([
    ['ko', '이 파일 작업을 수행할 권한이 없습니다.', '서버에 이 파일 작업에 필요한 파일시스템 권한이 없습니다.'],
    ['en', 'You do not have permission to perform this file operation.', 'The server lacks the filesystem permissions needed for this operation.'],
  ])('shows a denied rename in %s and keeps detailed server errors', async (language: string, expected: string, storageDenied: string) => {
    await i18n.changeLanguage(language);
    const { result } = renderHook(() => useFileOperations('/', { id: 1, name: 'Workspace' } as never));
    h.apiFetch.mockResolvedValueOnce(jsonResponse({ error: 'Forbidden' }, 403));
    h.apiFetch.mockResolvedValueOnce(jsonResponse({ error: 'Permission denied' }, 403));
    h.apiFetch.mockResolvedValueOnce(jsonResponse({ message: 'Access denied: invalid path' }, 403));

    await act(async () => {
      for (let attempt = 0; attempt < 3; attempt++) {
        await result.current.handleRename('/report.pdf', 'renamed.pdf');
      }
    });

    expect(h.message.error.mock.calls).toEqual([[expected], [storageDenied], ['Access denied: invalid path']]);
  });

  it('falls back to the rename error message when the server returns a non-JSON error body', async () => {
    h.apiFetch.mockResolvedValueOnce(new Response('bad gateway', {
      status: 502,
      headers: { 'Content-Type': 'text/plain' },
    }));

    const { result } = renderHook(() => useFileOperations('/', { id: 1, name: 'Workspace' } as never));

    await act(async () => {
      await result.current.handleRename('/report.pdf', 'renamed.pdf');
    });

    expect(h.message.error).toHaveBeenCalledWith('fileOperations.renameFailed');
  });

  it('falls back to the delete error message when the server returns a non-JSON error body', async () => {
    h.apiFetch.mockResolvedValueOnce(new Response('bad gateway', {
      status: 502,
      headers: { 'Content-Type': 'text/plain' },
    }));

    const { result } = renderHook(() => useFileOperations('/', { id: 1, name: 'Workspace' } as never));

    await act(async () => {
      await result.current.handleDelete({ path: '/report.pdf', name: 'report.pdf', isDir: false });
    });

    const confirmConfig = h.modal.confirm.mock.calls[0]?.[0] as { onOk?: () => Promise<void> } | undefined;
    if (!confirmConfig?.onOk) {
      throw new Error('delete confirm handler was not registered');
    }

    const onOk = confirmConfig.onOk;

    await act(async () => {
      await onOk();
    });

    expect(h.message.error).toHaveBeenCalledWith('fileOperations.moveToTrashFailed');
  });
});
