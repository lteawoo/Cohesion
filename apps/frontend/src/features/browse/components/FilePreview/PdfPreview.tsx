import { LeftOutlined, RightOutlined } from '@ant-design/icons';
import { Button, Tooltip } from 'antd';
import { AnnotationMode, getDocument, PasswordException, PDFWorker } from 'pdfjs-dist/legacy/build/pdf.mjs';
import type { PDFDocumentLoadingTask, PDFDocumentProxy, PDFPageProxy, RenderTask } from 'pdfjs-dist';
import workerUrl from 'pdfjs-dist/legacy/build/pdf.worker.min.mjs?url';
import { useEffect, useMemo, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import './PdfPreview.css';

const MAX_DISPLAY_WIDTH = 960;
const MAX_CANVAS_DIMENSION = 4096;
const MAX_CANVAS_PIXELS = 8 * 1024 * 1024;
const LOAD_TIMEOUT_MS = 20_000;
const WORKER_SHUTDOWN_TIMEOUT_MS = 1_000;

type PdfError = 'pdfError' | 'pdfPasswordProtected';
type DocumentResult = { url: string } & ({ pdf: PDFDocumentProxy } | { error: PdfError });
type PageRequest = { number: number; width: number };
type PageResult = { request: PageRequest; status: 'rendered' | 'error' };

function fitPage(page: PDFPageProxy, canvas: HTMLCanvasElement, availableWidth: number) {
  const { width, height } = page.getViewport({ scale: 1 });
  if (!Number.isFinite(width) || !Number.isFinite(height) || width <= 0 || height <= 0) {
    throw new Error('Invalid PDF page dimensions');
  }

  const displayScale = Math.min(availableWidth / width, MAX_CANVAS_DIMENSION / height);
  const renderScale = Math.min(
    displayScale * Math.min(window.devicePixelRatio || 1, 2),
    MAX_CANVAS_DIMENSION / Math.max(width, height),
    Math.sqrt(MAX_CANVAS_PIXELS / width / height),
  );
  const viewport = page.getViewport({ scale: renderScale });
  canvas.width = Math.max(1, Math.floor(viewport.width));
  canvas.height = Math.max(1, Math.floor(viewport.height));
  canvas.style.width = `${width * displayScale}px`;
  return viewport;
}

function PdfDocumentView({ pdf }: { pdf: PDFDocumentProxy }) {
  const { t } = useTranslation();
  const pageContainer = useRef<HTMLDivElement>(null);
  const canvasRef = useRef<HTMLCanvasElement>(null);
  const [width, setWidth] = useState(0);
  const [pageNumber, setPageNumber] = useState(1);
  const [renderedPage, setRenderedPage] = useState<PageResult>();
  const request = useMemo(() => ({ number: pageNumber, width }), [pageNumber, width]);

  useEffect(() => {
    const container = pageContainer.current;
    if (!container) return;
    const observer = new ResizeObserver(([entry]) => {
      setWidth(Math.min(MAX_DISPLAY_WIDTH, Math.floor(entry.contentRect.width)));
    });
    observer.observe(container);
    return () => observer.disconnect();
  }, []);

  useEffect(() => {
    const canvas = canvasRef.current;
    if (!canvas || request.width <= 0) return;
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
        const viewport = fitPage(page, canvas, request.width);
        render = page.render({ canvas, viewport, annotationMode: AnnotationMode.DISABLE });
        await render.promise;
        if (active) setRenderedPage({ request, status: 'rendered' });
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
  }, [pdf, request]);

  const status = renderedPage?.request === request
    ? renderedPage.status
    : 'loading';

  return (
    <div className="file-preview-pdf">
      {pdf.numPages > 1 && (
        <div className="file-preview-pdf-navigation">
          <Tooltip title={t('filePreview.pdfPreviousPage')} trigger={['hover', 'focus']} getPopupContainer={(node) => node.parentElement!}>
            <Button
              aria-label={t('filePreview.pdfPreviousPage')}
              icon={<LeftOutlined />}
              aria-disabled={pageNumber === 1}
              onClick={() => setPageNumber((page) => Math.max(1, page - 1))}
            />
          </Tooltip>
          <span aria-live="polite">{t('filePreview.pdfPageNumber', { page: pageNumber, total: pdf.numPages })}</span>
          <Tooltip title={t('filePreview.pdfNextPage')} trigger={['hover', 'focus']} getPopupContainer={(node) => node.parentElement!}>
            <Button
              aria-label={t('filePreview.pdfNextPage')}
              icon={<RightOutlined />}
              aria-disabled={pageNumber === pdf.numPages}
              onClick={() => setPageNumber((page) => Math.min(pdf.numPages, page + 1))}
            />
          </Tooltip>
        </div>
      )}
      <div className="file-preview-pdf-page" ref={pageContainer}>
        {status === 'loading' && (
          <p className="file-preview-pdf-status" role="status">{t('filePreview.pdfLoading')}</p>
        )}
        {status === 'error' && (
          <p className="file-preview-pdf-status" role="alert">{t('filePreview.pdfError')}</p>
        )}
        <canvas
          key={pageNumber}
          ref={canvasRef}
          hidden={status !== 'rendered'}
          role="img"
          aria-label={t('filePreview.pdfCanvasLabel', { page: pageNumber })}
        />
      </div>
    </div>
  );
}

export default function PdfPreview({ url }: { url: string }) {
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
  return <PdfDocumentView key={current.pdf.loadingTask.docId} pdf={current.pdf} />;
}
