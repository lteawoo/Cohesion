import { LeftOutlined, RightOutlined } from '@ant-design/icons';
import { Button, Tooltip } from 'antd';
import { useCallback, useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { fetchComicPage, type ComicPreview } from '@/api/filePreview';
import ImageViewer from './ImageViewer';

function useComicPage(url: string | undefined) {
  const [loaded, setLoaded] = useState<{ request: string; src?: string; status?: string }>();

  if (loaded && loaded.request !== url) setLoaded(undefined);

  useEffect(() => {
    if (!url) return;
    const controller = new AbortController();
    let src: string | undefined;
    fetchComicPage(url, controller.signal).then((result) => {
      if (controller.signal.aborted) return;
      if (result.kind === 'image') {
        src = URL.createObjectURL(result.blob);
        setLoaded({ request: url, src });
      } else {
        setLoaded({ request: url, status: result.kind });
      }
    }).catch(() => {
      if (!controller.signal.aborted) setLoaded({ request: url, status: 'error' });
    });
    return () => {
      controller.abort();
      if (src) URL.revokeObjectURL(src);
    };
  }, [url]);

  return loaded?.request === url ? loaded : undefined;
}

interface ComicReaderProps {
  preview: ComicPreview;
  fileName: string;
  onOpened: () => void;
  initialPage?: number;
  onPageRead?: (page: number, total: number) => void;
}

export default function ComicReader({ preview, fileName, onOpened, initialPage = 1, onPageRead }: ComicReaderProps) {
  const { t } = useTranslation();
  const [page, setPage] = useState(() => Math.max(1, Math.min(preview.pageCount, initialPage)));
  const lastPage = useRef(page);
  const root = useRef<HTMLDivElement>(null);
  const { pageCount, url } = preview;
  const loaded = useComicPage(pageCount ? url + '&page=' + page : undefined);
  const turn = useCallback((step: number) => {
    // Page controls can become disabled while the next image loads.
    // Keep keyboard focus inside the reader across that transition.
    if (root.current?.contains(document.activeElement)) root.current.focus({ preventScroll: true });
    setPage((current) => Math.max(1, Math.min(pageCount, current + step)));
  }, [pageCount]);

  useEffect(() => {
    const dialog = root.current?.closest('dialog');
    if (!dialog) return;
    function keydown(event: KeyboardEvent) {
      if (event.defaultPrevented || event.altKey || event.ctrlKey || event.metaKey || event.shiftKey) return;
      if (event.key !== 'ArrowLeft' && event.key !== 'ArrowRight') return;
      const element = event.target;
      if (!(element instanceof Element) || element.closest('input, textarea, select, [contenteditable="true"]')) return;
      const scroll = element.closest('.image-viewer-scroll');
      if (scroll && scroll.scrollWidth > scroll.clientWidth) return;
      event.preventDefault();
      event.stopPropagation();
      turn(event.key === 'ArrowRight' ? 1 : -1);
    }
    dialog.addEventListener('keydown', keydown);
    return () => dialog.removeEventListener('keydown', keydown);
  }, [turn]);

  if (!pageCount) return <p className="file-preview-status" role="status">{t('filePreview.comicEmpty')}</p>;
  const previous = t('filePreview.comicPreviousPage');
  const next = t('filePreview.comicNextPage');
  const navigation = <div className="comic-reader-navigation">
    <Tooltip title={previous} trigger={['hover', 'focus']} getPopupContainer={node => node.parentElement!}>
      <Button type="text" icon={<LeftOutlined />} aria-label={previous} disabled={page === 1} onClick={() => turn(-1)} />
    </Tooltip>
    <output className="comic-reader-position">{page} / {pageCount}</output>
    <Tooltip title={next} trigger={['hover', 'focus']} getPopupContainer={node => node.parentElement!}>
      <Button type="text" icon={<RightOutlined />} aria-label={next} disabled={page === pageCount} onClick={() => turn(1)} />
    </Tooltip>
  </div>;

  return <div className="comic-reader" ref={root} role="group" aria-label={fileName} tabIndex={-1}>
    <ImageViewer url={loaded?.src} onOpened={() => {
      onOpened();
      if (page !== lastPage.current) {
        lastPage.current = page;
        onPageRead?.(page, pageCount);
      }
    }} status={t(`filePreview.${loaded?.status || 'loading'}`)}
      fileName={t('filePreview.comicPageLabel', { name: fileName, page })}
      navigation={navigation} onSwipe={turn} />
  </div>;
}
