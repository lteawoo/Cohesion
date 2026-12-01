import { act, render } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import PdfPreview from './PdfPreview';

const pdfjs = vi.hoisted(() => ({
  getDocument: vi.fn(),
  destroyWorker: vi.fn(),
  PasswordException: class extends Error {},
}));

vi.mock('pdfjs-dist/legacy/build/pdf.mjs', () => ({
  AnnotationMode: { DISABLE: 0 },
  getDocument: pdfjs.getDocument,
  PasswordException: pdfjs.PasswordException,
  PDFWorker: { create: () => ({ destroy: pdfjs.destroyWorker }) },
}));

vi.mock('react-i18next', () => ({
  useTranslation: () => ({
    t: (key: string, params?: { page: number }) => params ? `${key} ${params.page}` : key,
  }),
}));

const terminate = vi.fn();

function deferred<T>() {
  let resolve!: (value: T) => void;
  let reject!: (reason: unknown) => void;
  const promise = new Promise<T>((done, fail) => {
    resolve = done;
    reject = fail;
  });
  return { promise, resolve, reject };
}

beforeEach(() => {
  vi.clearAllMocks();
  vi.stubGlobal('Worker', class extends EventTarget {
    terminate = terminate;
  });
  vi.stubGlobal('ResizeObserver', class {
    callback: ResizeObserverCallback;

    constructor(callback: ResizeObserverCallback) {
      this.callback = callback;
    }

    observe() {
      const size = { contentRect: { width: 720 } } as ResizeObserverEntry;
      this.callback([size], this as unknown as ResizeObserver);
    }

    disconnect() {}
  });
});

afterEach(() => vi.unstubAllGlobals());

describe('PdfPreview', () => {
  it('cancels an earlier page and fits the current page within the canvas bounds', async () => {
    const firstRenderStarted = deferred<void>();
    const firstRender = deferred<void>();
    const cancel = vi.fn(() => firstRender.reject(new Error('cancelled')));
    const getViewport = ({ scale }: { scale: number }) => ({
      width: 120_000 * scale,
      height: 1_200_000 * scale,
    });
    const firstPage = { getViewport, cleanup: vi.fn(), render: vi.fn(() => {
      firstRenderStarted.resolve();
      return { cancel, promise: firstRender.promise };
    }) };
    const secondPage = { getViewport, cleanup: vi.fn(), render: vi.fn(() => ({
      cancel: vi.fn(),
      promise: Promise.resolve(),
    })) };
    const destroy = vi.fn(() => Promise.resolve());
    pdfjs.getDocument.mockReturnValue({
      destroy,
      promise: Promise.resolve({
        loadingTask: { docId: 'first' },
        numPages: 2,
        getPage: async (page: number) => page === 1 ? firstPage : secondPage,
      }),
    });

    const { findByRole, queryByRole, unmount } = render(<PdfPreview bytes={new ArrayBuffer(8)} />);
    const next = await findByRole('button', { name: 'filePreview.pdfNextPage' });
    await firstRenderStarted.promise;
    next.focus();
    act(() => next.click());
    const canvas = await findByRole('img', { name: 'filePreview.pdfCanvasLabel 2' }) as HTMLCanvasElement;

    expect(cancel).toHaveBeenCalledOnce();
    expect(firstPage.cleanup).toHaveBeenCalledOnce();
    expect(canvas.width * canvas.height).toBeLessThanOrEqual(8 * 1024 * 1024);
    expect(Math.max(canvas.width, canvas.height)).toBeLessThanOrEqual(4096);
    expect(queryByRole('img', { name: 'filePreview.pdfCanvasLabel 1' })).toBeNull();
    expect(next.getAttribute('aria-disabled')).toBe('true');
    expect(document.activeElement).toBe(next);

    await act(async () => unmount());
    expect(terminate).toHaveBeenCalledOnce();
    expect(destroy).toHaveBeenCalledOnce();
  });

  it('releases a superseded document and reports a password-protected replacement', async () => {
    const first = deferred<unknown>();
    const destroyFirst = vi.fn(() => Promise.resolve());
    const destroySecond = vi.fn(() => Promise.resolve());
    pdfjs.getDocument
      .mockReturnValueOnce({ destroy: destroyFirst, promise: first.promise })
      .mockImplementationOnce(() => ({
        destroy: destroySecond,
        promise: Promise.reject(new pdfjs.PasswordException()),
      }));

    const { findByRole, getByRole, rerender } = render(<PdfPreview bytes={new ArrayBuffer(8)} />);
    rerender(<PdfPreview bytes={new ArrayBuffer(16)} />);
    const alert = await findByRole('alert');
    expect(alert.textContent).toBe('filePreview.pdfPasswordProtected');
    expect(destroyFirst).toHaveBeenCalledOnce();
    expect(destroySecond).toHaveBeenCalledOnce();

    await act(async () => first.resolve({ numPages: 10 }));
    expect(getByRole('alert').textContent).toBe('filePreview.pdfPasswordProtected');
    expect(terminate).toHaveBeenCalledTimes(2);
  });
});
