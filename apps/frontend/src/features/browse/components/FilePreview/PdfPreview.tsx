import {
  ColumnHeightOutlined, ColumnWidthOutlined, LeftOutlined, RightOutlined,
  RotateRightOutlined, ZoomInOutlined, ZoomOutOutlined,
} from '@ant-design/icons';
import { Button, Tooltip } from 'antd';
import { AnnotationMode, getDocument, PasswordException, PDFWorker } from 'pdfjs-dist/legacy/build/pdf.mjs';
import type { PDFDocumentLoadingTask, PDFDocumentProxy, PDFPageProxy, RenderTask } from 'pdfjs-dist';
import workerUrl from 'pdfjs-dist/legacy/build/pdf.worker.min.mjs?url';
import { useEffect, useMemo, useRef, useState } from 'react';
import type { ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import './PdfPreview.css';

const MAX_CANVAS_DIMENSION = 4096;
const MAX_CANVAS_PIXELS = 8 * 1024 * 1024;
const LOAD_TIMEOUT_MS = 20_000;
const WORKER_SHUTDOWN_TIMEOUT_MS = 1_000;
const ZOOM_LEVELS = [50, 75, 100, 125, 150, 200, 250, 300, 400];
const DEFAULT_ZOOM_INDEX = ZOOM_LEVELS.indexOf(100);

type PdfError = 'pdfError' | 'pdfPasswordProtected';
type DocumentResult = { url: string } & ({ pdf: PDFDocumentProxy } | { error: PdfError });
type PageSize = { width: number; height: number };
type PageFit = 'page' | 'width';
type PageRequest = PageSize & { number: number; fit: PageFit; zoom: number; rotation: number };
type PageResult = { request: PageRequest; status: 'rendered' | 'error' };

function sizePage(page: PDFPageProxy, canvas: HTMLCanvasElement, request: PageRequest) {
  const rotation = (page.rotate + request.rotation) % 360;
  const { width, height } = page.getViewport({ scale: 1, rotation });
  if (!Number.isFinite(width) || !Number.isFinite(height) || width <= 0 || height <= 0) {
    throw new Error('Invalid PDF page dimensions');
  }

  const widthScale = request.width / width;
  const fitScale = request.fit === 'page' ? Math.min(widthScale, request.height / height) : widthScale;
  const displayScale = Math.min(fitScale, MAX_CANVAS_DIMENSION / Math.max(width, height)) * (request.zoom / 100);
  const renderScale = Math.min(
    displayScale * Math.min(window.devicePixelRatio || 1, 2),
    MAX_CANVAS_DIMENSION / Math.max(width, height),
    Math.sqrt(MAX_CANVAS_PIXELS / width / height),
  );
  const viewport = page.getViewport({ scale: renderScale, rotation });
  canvas.width = Math.max(1, Math.floor(viewport.width));
  canvas.height = Math.max(1, Math.floor(viewport.height));
  canvas.style.width = `${width * displayScale}px`;
  canvas.style.height = `${height * displayScale}px`;
  return viewport;
}

function PdfControl({ label, icon, disabled, pressed, onClick }: {
  label: string;
  icon: ReactNode;
  disabled?: boolean;
  pressed?: boolean;
  onClick: () => void;
}) {
  return (
    <Tooltip title={label} trigger={['hover', 'focus']} getPopupContainer={(node) => node.parentElement!}>
      <Button
        type="text"
        icon={icon}
        aria-label={label}
        aria-disabled={disabled}
        aria-pressed={pressed}
        onClick={disabled ? undefined : onClick}
      />
    </Tooltip>
  );
}

type ReaderPosition = { initialPage?: number; onPageRead?: (page: number, total: number) => void };

function PdfDocumentView({ pdf, onOpened, initialPage = 1, onPageRead }: ReaderPosition & { pdf: PDFDocumentProxy; onOpened?: () => void }) {
  const { t } = useTranslation();
  const scrollRef = useRef<HTMLDivElement>(null);
  const canvasRef = useRef<HTMLCanvasElement>(null);
  const [size, setSize] = useState<PageSize>({ width: 0, height: 0 });
  const [pageNumber, setPageNumber] = useState(() => Math.min(Math.max(initialPage, 1), pdf.numPages));
  const lastPage = useRef(pageNumber);
  const [pageDraft, setPageDraft] = useState<string | null>(null);
  const [fit, setFit] = useState<PageFit>('page');
  const [zoomIndex, setZoomIndex] = useState(DEFAULT_ZOOM_INDEX);
  const [rotation, setRotation] = useState(0);
  const [renderedPage, setRenderedPage] = useState<PageResult>();
  const zoom = ZOOM_LEVELS[zoomIndex];
  const request = useMemo(
    () => ({ ...size, number: pageNumber, fit, zoom, rotation }),
    [size, pageNumber, fit, zoom, rotation],
  );

  useEffect(() => {
    const container = scrollRef.current;
    if (!container) return;
    const observer = new ResizeObserver(([{ contentRect }]) => {
      const width = Math.floor(contentRect.width);
      const height = Math.floor(contentRect.height);
      setSize((current) => current.width === width && current.height === height ? current : { width, height });
    });
    observer.observe(container);
    return () => observer.disconnect();
  }, []);

  useEffect(() => {
    const canvas = canvasRef.current;
    const scroller = scrollRef.current;
    if (!canvas || !scroller || request.width <= 0 || request.height <= 0) return;
    let active = true;
    let page: PDFPageProxy | undefined;
    let render: RenderTask | undefined;
    const timeout = window.setTimeout(() => {
      active = false;
      render?.cancel();
      setRenderedPage({ request, status: 'error' });
    }, LOAD_TIMEOUT_MS);

    void (async () => {
      try {
        page = await pdf.getPage(request.number);
        if (!active) return;
        const anchorX = scroller.scrollLeft + scroller.clientWidth / 2;
        const anchorY = scroller.scrollTop + scroller.clientHeight / 2;
        const previousWidth = canvas.offsetWidth;
        const previousHeight = canvas.offsetHeight;
        const relativeX = previousWidth ? (anchorX - canvas.offsetLeft) / previousWidth : 0.5;
        const relativeY = previousHeight ? (anchorY - canvas.offsetTop) / previousHeight : 0;
        const viewport = sizePage(page, canvas, request);
        scroller.scrollLeft = canvas.offsetLeft + relativeX * canvas.offsetWidth - scroller.clientWidth / 2;
        scroller.scrollTop = canvas.offsetTop + relativeY * canvas.offsetHeight - scroller.clientHeight / 2;
        render = page.render({ canvas, viewport, annotationMode: AnnotationMode.DISABLE });
        await render.promise;
        if (active) {
          setRenderedPage({ request, status: 'rendered' });
          onOpened?.();
          if (request.number !== lastPage.current) {
            lastPage.current = request.number;
            onPageRead?.(request.number, pdf.numPages);
          }
        }
      } catch {
        if (active) setRenderedPage({ request, status: 'error' });
      } finally {
        window.clearTimeout(timeout);
      }
    })();

    return () => {
      active = false;
      window.clearTimeout(timeout);
      render?.cancel();
      page?.cleanup();
      canvas.width = 0;
      canvas.height = 0;
    };
  }, [pdf, request, onOpened, onPageRead]);

  const status = renderedPage?.request === request
    ? renderedPage.status
    : 'loading';

  const goToPage = (number: number) => {
    setPageDraft(null);
    setPageNumber(Math.min(Math.max(1, number), pdf.numPages));
  };

  const submitPage = () => {
    if (pageDraft !== null && /^\d+$/.test(pageDraft)) goToPage(Number(pageDraft));
    else setPageDraft(null);
  };

  const changeFit = (nextFit: PageFit) => {
    setFit(nextFit);
    setZoomIndex(DEFAULT_ZOOM_INDEX);
  };

  return (
    <div className="file-preview-pdf">
      <div className="file-preview-pdf-navigation" role="group" aria-label={t('filePreview.pdfToolbar')}>
        {pdf.numPages > 1 && <div className="file-preview-pdf-controls">
          <PdfControl label={t('filePreview.pdfPreviousPage')} icon={<LeftOutlined aria-hidden />}
            disabled={pageNumber === 1} onClick={() => goToPage(pageNumber - 1)} />
          <form className="file-preview-pdf-page-number" onSubmit={(event) => {
            event.preventDefault();
            submitPage();
          }}>
            <input
              aria-label={t('filePreview.pdfPageInput')}
              enterKeyHint="go"
              inputMode="numeric"
              dir="ltr"
              size={Math.max(2, String(pdf.numPages).length)}
              maxLength={Math.max(2, String(pdf.numPages).length)}
              value={pageDraft ?? pageNumber}
              onChange={(event) => setPageDraft(event.target.value)}
              onBlur={submitPage}
            />
            <span aria-hidden="true">/ {pdf.numPages}</span>
          </form>
          <span className="file-preview-pdf-announcement" aria-live="polite">
            {t('filePreview.pdfPageNumber', { page: pageNumber, total: pdf.numPages })}
          </span>
          <PdfControl label={t('filePreview.pdfNextPage')} icon={<RightOutlined aria-hidden />}
            disabled={pageNumber === pdf.numPages} onClick={() => goToPage(pageNumber + 1)} />
        </div>}
        <div className="file-preview-pdf-controls">
          <PdfControl label={t('filePreview.pdfZoomOut')} icon={<ZoomOutOutlined aria-hidden />}
            disabled={zoomIndex === 0} onClick={() => setZoomIndex(zoomIndex - 1)} />
          <output className="file-preview-pdf-zoom">{zoom}%</output>
          <PdfControl label={t('filePreview.pdfZoomIn')} icon={<ZoomInOutlined aria-hidden />}
            disabled={zoomIndex === ZOOM_LEVELS.length - 1} onClick={() => setZoomIndex(zoomIndex + 1)} />
          <PdfControl label={t('filePreview.pdfFitPage')} icon={<ColumnHeightOutlined aria-hidden />}
            pressed={fit === 'page' && zoomIndex === DEFAULT_ZOOM_INDEX} onClick={() => changeFit('page')} />
          <PdfControl label={t('filePreview.pdfFitWidth')} icon={<ColumnWidthOutlined aria-hidden />}
            pressed={fit === 'width' && zoomIndex === DEFAULT_ZOOM_INDEX} onClick={() => changeFit('width')} />
          <PdfControl label={t('filePreview.pdfRotate')} icon={<RotateRightOutlined aria-hidden />}
            onClick={() => setRotation((current) => (current + 90) % 360)} />
        </div>
      </div>
      <div className="file-preview-pdf-stage">
        <div
          className="file-preview-pdf-viewport"
          ref={scrollRef}
          tabIndex={0}
          role="region"
          aria-label={t('filePreview.pdfPageViewport')}
          onKeyDown={(event) => {
            if (event.altKey || event.ctrlKey || event.metaKey || event.shiftKey) return;
            const step = event.key === 'ArrowLeft' ? -1 : event.key === 'ArrowRight' ? 1 : 0;
            if (!step) return;
            event.stopPropagation();
            if (event.currentTarget.scrollWidth > event.currentTarget.clientWidth) return;
            event.preventDefault();
            goToPage(pageNumber + step);
          }}
        >
          <div className="file-preview-pdf-page">
            <canvas
              key={pageNumber}
              ref={canvasRef}
              hidden={status !== 'rendered'}
              role="img"
              aria-label={t('filePreview.pdfCanvasLabel', { page: pageNumber })}
            />
          </div>
        </div>
        {status === 'loading' && (
          <p className="file-preview-pdf-status" role="status">{t('filePreview.pdfLoading')}</p>
        )}
        {status === 'error' && (
          <p className="file-preview-pdf-status" role="alert">{t('filePreview.pdfError')}</p>
        )}
      </div>
    </div>
  );
}

export default function PdfPreview({ url, onOpened, initialPage, onPageRead }: ReaderPosition & { url: string; onOpened?: () => void }) {
  const { t } = useTranslation();
  const [result, setResult] = useState<DocumentResult>();

  useEffect(() => {
    let worker: Worker | undefined;
    let pdfWorker: PDFWorker | undefined;
    let task: PDFDocumentLoadingTask | undefined;
    let loadTimer: number | undefined;
    let disposed = false;

    const dispose = () => {
      if (disposed) return;
      disposed = true;
      window.clearTimeout(loadTimer);
      const terminate = () => {
        window.clearTimeout(shutdownTimer);
        pdfWorker?.destroy();
        worker?.terminate();
      };
      // Finish releasing the worker even if it cannot acknowledge destruction.
      const shutdownTimer = window.setTimeout(terminate, WORKER_SHUTDOWN_TIMEOUT_MS);
      if (task) void task.destroy().then(terminate, terminate);
      else terminate();
    };

    const fail = (error: PdfError) => {
      if (disposed) return;
      setResult({ url, error });
      dispose();
    };

    try {
      // An explicit, local worker prevents a failed worker from parsing PDFs on the UI thread.
      worker = new Worker(workerUrl, { type: 'module' });
      worker.addEventListener('error', () => fail('pdfError'));
      pdfWorker = PDFWorker.create({ port: worker });
      const resources = new URL(`${import.meta.env.BASE_URL}pdfjs/`, window.location.href).href;
      task = getDocument({
        url,
        disableAutoFetch: true,
        disableStream: true,
        worker: pdfWorker,
        cMapUrl: `${resources}cmaps/`,
        iccUrl: `${resources}iccs/`,
        standardFontDataUrl: `${resources}standard_fonts/`,
        wasmUrl: `${resources}wasm/`,
        useWorkerFetch: true,
        enableXfa: false,
        disableWorkerRendering: true,
        maxImageSize: 32 * 1024 * 1024,
        canvasMaxAreaInBytes: 32 * 1024 * 1024,
        stopAtErrors: true,
      });
      loadTimer = window.setTimeout(() => fail('pdfError'), LOAD_TIMEOUT_MS);
      void task.promise.then(
        (pdf) => {
          if (disposed) return;
          window.clearTimeout(loadTimer);
          setResult({ url, pdf });
        },
        (error: unknown) => fail(error instanceof PasswordException ? 'pdfPasswordProtected' : 'pdfError'),
      );
    } catch {
      // Defer synchronous construction errors so they also honor effect cleanup.
      queueMicrotask(() => fail('pdfError'));
    }

    return dispose;
  }, [url]);

  const current = result?.url === url ? result : undefined;
  if (!current) {
    return <p className="file-preview-pdf-status" role="status">{t('filePreview.pdfLoading')}</p>;
  }
  if ('error' in current) {
    return <p className="file-preview-pdf-status" role="alert">{t(`filePreview.${current.error}`)}</p>;
  }
  return <PdfDocumentView key={current.pdf.loadingTask.docId} pdf={current.pdf} onOpened={onOpened} initialPage={initialPage} onPageRead={onPageRead} />;
}
