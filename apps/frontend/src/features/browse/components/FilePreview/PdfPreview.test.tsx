import { act, render } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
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
      const size = { contentRect: { width: 720, height: 600 } } as ResizeObserverEntry;
      this.callback([size], this as unknown as ResizeObserver);
    }

    unobserve() {}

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
    const firstPage = { rotate: 0, getViewport, cleanup: vi.fn(), render: vi.fn(() => {
      firstRenderStarted.resolve();
      return { cancel, promise: firstRender.promise };
    }) };
    const secondPage = { rotate: 0, getViewport, cleanup: vi.fn(), render: vi.fn(() => ({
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

    const onOpened = vi.fn();
    const { findByRole, queryByRole, unmount } = render(<PdfPreview url="/first.pdf" onOpened={onOpened} />);
    const next = await findByRole('button', { name: 'filePreview.pdfNextPage' });
    await firstRenderStarted.promise;
    expect(onOpened).not.toHaveBeenCalled();
    next.focus();
    act(() => next.click());
    const canvas = await findByRole('img', { name: 'filePreview.pdfCanvasLabel 2' }) as HTMLCanvasElement;

    expect(onOpened).toHaveBeenCalledOnce();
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

  it('jumps by page number and re-renders the document for zoom, fit and rotation', async () => {
    const user = userEvent.setup();
    const getViewport = vi.fn(({ scale, rotation }: { scale: number; rotation: number }) => ({
      width: scale * (rotation % 180 === 90 ? 600 : 900),
      height: scale * (rotation % 180 === 90 ? 900 : 600),
    }));
    const page = {
      rotate: 90,
      getViewport,
      cleanup: vi.fn(),
      render: vi.fn(() => ({ cancel: vi.fn(), promise: Promise.resolve() })),
    };
    pdfjs.getDocument.mockReturnValue({
      destroy: vi.fn(() => Promise.resolve()),
      promise: Promise.resolve({
        loadingTask: { docId: 'document' },
        numPages: 12,
        getPage: async () => page,
      }),
    });

    const onPageRead = vi.fn();
    const { findByRole, getByRole } = render(<PdfPreview url="/document.pdf" initialPage={7} onPageRead={onPageRead} />);
    await findByRole('img', { name: 'filePreview.pdfCanvasLabel 7' });
    expect(onPageRead).not.toHaveBeenCalled();
    const input = getByRole('textbox', { name: 'filePreview.pdfPageInput' }) as HTMLInputElement;
    await user.clear(input);
    await user.type(input, '12{Enter}');
    const findPage = () => findByRole('img', { name: 'filePreview.pdfCanvasLabel 12' });
    const canvas = await findPage();
    expect(parseFloat(canvas.style.width)).toBeCloseTo(400);

    await user.click(getByRole('button', { name: 'filePreview.pdfZoomIn' }));
    expect(parseFloat((await findPage()).style.width)).toBeCloseTo(500);
    await user.click(getByRole('button', { name: 'filePreview.pdfFitWidth' }));
    expect(parseFloat((await findPage()).style.width)).toBeCloseTo(720);
    await user.click(getByRole('button', { name: 'filePreview.pdfRotate' }));
    await findPage();
    expect(getViewport).toHaveBeenLastCalledWith(expect.objectContaining({ rotation: 180 }));

    const viewport = getByRole('region', { name: 'filePreview.pdfPageViewport' });
    viewport.focus();
    await user.keyboard('{ArrowLeft}');
    await findByRole('img', { name: 'filePreview.pdfCanvasLabel 11' });
    expect(input.value).toBe('11');
    expect(onPageRead.mock.calls).toEqual([[12, 12], [11, 12]]);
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

    const { findByRole, getByRole, rerender } = render(<PdfPreview url="/first.pdf" />);
    rerender(<PdfPreview url="/second.pdf" />);
    const alert = await findByRole('alert');
    expect(alert.textContent).toBe('filePreview.pdfPasswordProtected');
    expect(destroyFirst).toHaveBeenCalledOnce();
    expect(destroySecond).toHaveBeenCalledOnce();

    await act(async () => first.resolve({ numPages: 10 }));
    expect(getByRole('alert').textContent).toBe('filePreview.pdfPasswordProtected');
    expect(terminate).toHaveBeenCalledTimes(2);
  });
});
