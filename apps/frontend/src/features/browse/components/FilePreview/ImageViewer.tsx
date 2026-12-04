import { CompressOutlined, ZoomInOutlined, ZoomOutOutlined } from '@ant-design/icons';
import { Button, Tooltip } from 'antd';
import { useEffect, useLayoutEffect, useRef, useState } from 'react';
import type { PointerEvent, ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import './ImageViewer.css';

const GUTTER = 16;
const FIT_ZOOM = 100;
const MIN_ZOOM = 25;
const MAX_ZOOM = 400;
const ZOOM_STEP = 25;

interface Size {
  width: number;
  height: number;
}

interface Point {
  x: number;
  y: number;
}

interface ImageViewerProps {
  url?: string;
  fileName: string;
  navigation?: ReactNode;
  onOpened?: () => void;
  status?: string;
  onSwipe?: (step: number) => void;
}

export default function ImageViewer({ url, fileName, navigation, status, onSwipe, onOpened }: ImageViewerProps) {
  const { t } = useTranslation();
  const stageRef = useRef<HTMLDivElement>(null);
  const scrollRef = useRef<HTMLDivElement>(null);
  const zoomCenter = useRef<Point | null>(null);
  const drag = useRef<{ pointerId: number; origin: Point } | null>(null);
  const [stage, setStage] = useState<Size>({ width: 0, height: 0 });
  const swipeStart = useRef<Point | null>(null);
  const [loaded, setLoaded] = useState<Size & { url: string }>();
  const [failedUrl, setFailedUrl] = useState<string>();
  const image = loaded?.url === url ? loaded : undefined;
  const failed = !!url && failedUrl === url;
  const [zoom, setZoom] = useState(FIT_ZOOM);

  useEffect(() => {
    const node = stageRef.current;
    if (!node) return;
    const observer = new ResizeObserver(([entry]) => {
      const { width, height } = entry.contentRect;
      setStage({ width: Math.floor(width), height: Math.floor(height) });
    });
    observer.observe(node);
    return () => observer.disconnect();
  }, []);

  useLayoutEffect(() => {
    const scroll = scrollRef.current;
    const center = zoomCenter.current;
    if (!scroll || !center) return;
    scroll.scrollLeft = center.x * scroll.scrollWidth - scroll.clientWidth / 2;
    scroll.scrollTop = center.y * scroll.scrollHeight - scroll.clientHeight / 2;
    zoomCenter.current = null;
  }, [zoom]);

  const availableWidth = Math.max(0, stage.width - GUTTER * 2);
  const availableHeight = Math.max(0, stage.height - GUTTER * 2);
  const fitScale = image ? Math.min(1, availableWidth / image.width, availableHeight / image.height) : 0;
  const scale = fitScale * zoom / FIT_ZOOM;
  const renderedWidth = image && scale ? image.width * scale : undefined;
  const canPan = Boolean(image && zoom > FIT_ZOOM
    && (image.width * scale > availableWidth || image.height * scale > availableHeight));

  function changeZoom(nextZoom: number) {
    const scroll = scrollRef.current;
    if (!scroll || nextZoom === zoom) return;
    zoomCenter.current = {
      x: (scroll.scrollLeft + scroll.clientWidth / 2) / scroll.scrollWidth,
      y: (scroll.scrollTop + scroll.clientHeight / 2) / scroll.scrollHeight,
    };
    setZoom(nextZoom);
  }

  function startDrag(event: PointerEvent<HTMLImageElement>) {
    const scroll = scrollRef.current;
    if (!scroll || !canPan || event.pointerType !== 'mouse' || event.button !== 0) return;
    event.preventDefault();
    event.currentTarget.setPointerCapture(event.pointerId);
    drag.current = {
      pointerId: event.pointerId,
      origin: { x: scroll.scrollLeft + event.clientX, y: scroll.scrollTop + event.clientY },
    };
  }

  function moveDrag(event: PointerEvent<HTMLImageElement>) {
    const scroll = scrollRef.current;
    const current = drag.current;
    if (!scroll || !current || current.pointerId !== event.pointerId) return;
    scroll.scrollLeft = current.origin.x - event.clientX;
    scroll.scrollTop = current.origin.y - event.clientY;
  }

  const zoomOutLabel = t('filePreview.imageZoomOut');
  const zoomInLabel = t('filePreview.imageZoomIn');

  return (
    <div className="image-viewer">
      {(!failed || navigation) && (
        <div className={navigation ? "image-viewer-tools image-viewer-tools--comic" : "image-viewer-tools"}>
          {navigation}
          <Tooltip title={zoomOutLabel} trigger={['hover', 'focus']} getPopupContainer={(node) => node.parentElement!}>
            <Button type="text" icon={<ZoomOutOutlined aria-hidden />} aria-label={zoomOutLabel}
              disabled={!image || zoom === MIN_ZOOM} onClick={() => changeZoom(zoom - ZOOM_STEP)} />
          </Tooltip>
          <output className="image-viewer-zoom">{zoom}%</output>
          <Tooltip title={zoomInLabel} trigger={['hover', 'focus']} getPopupContainer={(node) => node.parentElement!}>
            <Button type="text" icon={<ZoomInOutlined aria-hidden />} aria-label={zoomInLabel}
              disabled={!image || zoom === MAX_ZOOM} onClick={() => changeZoom(zoom + ZOOM_STEP)} />
          </Tooltip>
          <Tooltip title={t('filePreview.imageFit')} trigger={['hover', 'focus']} getPopupContainer={node => node.parentElement!}>
            <Button type="text" icon={<CompressOutlined aria-hidden />} disabled={!image}
              className="image-viewer-fit" aria-label={t('filePreview.imageFit')}
              aria-pressed={zoom === FIT_ZOOM} onClick={() => changeZoom(FIT_ZOOM)}>
              <span className="image-viewer-fit-label">{t('filePreview.imageFit')}</span>
            </Button>
          </Tooltip>
        </div>
      )}
      <div ref={stageRef} className="image-viewer-stage"
        style={{ touchAction: onSwipe && !canPan ? 'pan-y pinch-zoom' : undefined }}
        onTouchStart={(event) => {
          const touch = event.touches[0];
          swipeStart.current = onSwipe && !canPan && event.touches.length === 1 ? { x: touch.clientX, y: touch.clientY } : null;
        }}
        onTouchCancel={() => { swipeStart.current = null; }}
        onTouchEnd={(event) => {
          const start = swipeStart.current;
          swipeStart.current = null;
          if (!start || !onSwipe || event.touches.length) return;
          const touch = event.changedTouches[0];
          const dx = touch.clientX - start.x;
          const dy = touch.clientY - start.y;
          if (Math.abs(dx) >= 48 && Math.abs(dx) > Math.abs(dy) * 1.5) onSwipe(dx < 0 ? 1 : -1);
        }}>
        {failed || !url ? <p className="file-preview-status" role="status">{failed ? t('filePreview.renderError') : status}</p> : (
          <div ref={scrollRef} className="image-viewer-scroll" tabIndex={canPan ? 0 : undefined}
            role={canPan ? 'region' : undefined} aria-label={canPan ? fileName : undefined}
            onKeyDown={(event) => {
              const scroll = event.currentTarget;
              if (scroll.scrollWidth > scroll.clientWidth && (event.key === 'ArrowLeft' || event.key === 'ArrowRight')) {
                event.stopPropagation();
              }
            }}>
            <div className="image-viewer-canvas" style={{ padding: GUTTER }}>
              <img key={url} className={`image-viewer-image${canPan ? ' image-viewer-image--pannable' : ''}`}
                style={{ width: renderedWidth }} src={url} alt={fileName} draggable={false}
                onLoad={({ currentTarget }) => {
                  setLoaded({ url, width: currentTarget.naturalWidth, height: currentTarget.naturalHeight });
                  onOpened?.();
                }}
                onError={() => setFailedUrl(url)} onPointerDown={startDrag} onPointerMove={moveDrag}
                onLostPointerCapture={() => { drag.current = null; }} />
            </div>
          </div>
        )}
      </div>
    </div>
  );
}
