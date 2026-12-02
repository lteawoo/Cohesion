import { EnterOutlined, LeftOutlined, LoadingOutlined, MinusOutlined, PlusOutlined, RightOutlined } from '@ant-design/icons';
import { Button, Tooltip } from 'antd';
import type { ButtonProps } from 'antd';
import { useEffect, useLayoutEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { fetchTextPage, type FilePreviewResult } from '@/api/filePreview';
import './TextViewer.css';

const minimumFontSize = 12;
const maximumFontSize = 24;
const fontSizeStep = 2;

function TextControl({ label, ...props }: ButtonProps & { label: string }) {
  return (
    <Tooltip title={label} trigger={['hover', 'focus']} placement="bottom" getPopupContainer={(node) => node.parentElement!}>
      <Button type="text" aria-label={label} {...props} />
    </Tooltip>
  );
}

export default function TextViewer({ first }: { first: Extract<FilePreviewResult, { kind: 'text' }> }) {
  const { t } = useTranslation();
  const [history, setHistory] = useState<string[]>([]);
  const [page, setPage] = useState(first);
  const [loadingDirection, setLoadingDirection] = useState<'previous' | 'next' | null>(null);
  const [error, setError] = useState('');
  const [wrap, setWrap] = useState(true);
  const [fontSize, setFontSize] = useState(14);
  const pending = useRef<AbortController | null>(null);
  const reader = useRef<HTMLDivElement>(null);
  const loading = loadingDirection !== null;

  useEffect(() => () => pending.current?.abort(), []);

  useLayoutEffect(() => {
    if (reader.current) {
      reader.current.scrollTop = 0;
      reader.current.scrollLeft = 0;
    }
  }, [page]);

  const load = async (url: string, back: boolean) => {
    if (pending.current) return;
    const controller = new AbortController();
    pending.current = controller;
    setLoadingDirection(back ? 'previous' : 'next');
    setError('');
    try {
      const data = await fetchTextPage(url, controller.signal);
      if (controller.signal.aborted) return;
      if (data.kind !== 'text') {
        setError(data.kind);
        return;
      }
      setHistory((current) => back ? current.slice(0, -1) : [...current, url]);
      setPage(data);
    } catch {
      if (!controller.signal.aborted) setError('error');
    } finally {
      pending.current = null;
      if (!controller.signal.aborted) setLoadingDirection(null);
    }
  };

  const previous = () => {
    if (pending.current || history.length === 0) return;
    if (history.length > 1) {
      void load(history[history.length - 2], true);
      return;
    }
    setHistory([]);
    setPage(first);
    setError('');
  };

  const previousDisabled = loading || history.length === 0;
  const next = page.next;
  const nextDisabled = loading || !next;

  return (
    <div className="text-viewer">
      <div className="text-viewer-controls">
        <div className="text-viewer-control-group">
          <TextControl label={t('filePreview.textWrap')} aria-pressed={wrap}
            icon={<EnterOutlined aria-hidden />} onClick={() => setWrap(!wrap)} />
          <TextControl label={t('filePreview.textFontSmaller')} icon={<MinusOutlined aria-hidden />}
            aria-disabled={fontSize === minimumFontSize}
            onClick={() => setFontSize((current) => Math.max(minimumFontSize, current - fontSizeStep))} />
          <output className="text-viewer-size" aria-label={t('filePreview.textFontSize')}>{fontSize}px</output>
          <TextControl label={t('filePreview.textFontLarger')} icon={<PlusOutlined aria-hidden />}
            aria-disabled={fontSize === maximumFontSize}
            onClick={() => setFontSize((current) => Math.min(maximumFontSize, current + fontSizeStep))} />
        </div>
        {first.next && (
          <div className="text-viewer-control-group">
            <TextControl label={t('filePreview.previousText')}
              icon={loadingDirection === 'previous' ? <LoadingOutlined aria-hidden /> : <LeftOutlined aria-hidden />}
              aria-disabled={previousDisabled} onClick={previousDisabled ? undefined : previous} />
            <output className="text-viewer-section" aria-label={t('filePreview.textSection')}>{history.length + 1}</output>
            <TextControl label={t('filePreview.moreText')}
              icon={loadingDirection === 'next' ? <LoadingOutlined aria-hidden /> : <RightOutlined aria-hidden />}
              aria-disabled={nextDisabled} onClick={next && !loading ? () => void load(next, false) : undefined} />
          </div>
        )}
      </div>
      {error && <p className="text-viewer-error" role="alert">{t('filePreview.' + error)}</p>}
      <div className="text-viewer-reader" ref={reader} tabIndex={0} role="region"
        aria-label={t('filePreview.textContent')} aria-busy={loading}
        onKeyDown={(event) => {
          if (event.key === 'ArrowLeft' || event.key === 'ArrowRight') event.stopPropagation();
        }}>
        <pre className="file-preview-text" dir="auto" data-wrap={wrap} style={{ fontSize }}>{page.text}</pre>
      </div>
    </div>
  );
}
