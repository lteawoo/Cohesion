import { ArrowLeftOutlined, DownloadOutlined, FolderOpenOutlined, LeftOutlined, RightOutlined } from '@ant-design/icons';
import { Tooltip, Button, Spin, theme } from 'antd';
import { lazy, Suspense, useEffect, useId, useLayoutEffect, useRef, useState } from 'react';
import type { CSSProperties } from 'react';
import { createPortal } from 'react-dom';
import { useTranslation } from 'react-i18next';
import { fetchFilePreview } from '@/api/filePreview';
import type { FilePreviewResult, MediaFilePreview } from '@/api/filePreview';
import { getFileCategory } from '../../utils/fileTypeUtils';
import type { FileNode } from '../../types';
import MediaPreview from './QualityPlayer';
import type { PlayablePreview } from './MediaPreview';
import TextPages from './TextPages';
import './filePreview.css';

const PdfPreview = lazy(() => import('./PdfPreview').catch(() => ({ default: PreviewRenderError })));

type LoadedPreview = Exclude<FilePreviewResult, { kind: 'image' } | MediaFilePreview>
  | { kind: 'image'; url: string }
  | PlayablePreview
  | { kind: 'loading' | 'mediaError' };

interface FilePreviewProps {
  file: FileNode;
  spaceId: number;
  mobile: boolean;
  previous?: FileNode;
  next?: FileNode;
  onNavigate: (path: string) => void;
  onClose: () => void;
  onDownload: () => void;
  location?: { label: string; onOpenFolder: () => void };
}

function PreviewLoading() {
  const { t } = useTranslation();

  return (
    <div className="file-preview-status" role="status">
      <Spin size="small" /> {t('filePreview.loading')}
    </div>
  );
}

function PreviewRenderError() {
  const { t } = useTranslation();
  return <p className="file-preview-status" role="status">{t('filePreview.renderError')}</p>;
}

function usePreviewRequest(spaceId: number, path: string, fileKey: string): LoadedPreview {
  const [loaded, setLoaded] = useState<{ fileKey: string; preview: LoadedPreview } | null>(null);
  if (loaded && loaded.fileKey !== fileKey) setLoaded(null);

  useEffect(() => {
    const controller = new AbortController();
    let imageUrl: string | undefined;
    const setPreview = (preview: LoadedPreview) => setLoaded({ fileKey, preview });
    const showRequestError = () => {
      if (!controller.signal.aborted) setPreview({ kind: 'error' });
    };

    fetchFilePreview(spaceId, path, controller.signal).then((result) => {
      if (controller.signal.aborted) return;
      if (result.kind === 'image') {
        imageUrl = URL.createObjectURL(result.blob);
        setPreview({ kind: 'image', url: imageUrl });
      } else if (result.kind === 'audio' || result.kind === 'video') {
        const media: PlayablePreview = {
          ...result,
          checking: false,
          onStatus: (status) => {
            if (controller.signal.aborted) return;
            if (typeof status === 'string') {
              const checking = status === 'checking';
              setLoaded((current) => {
                if (current?.fileKey !== fileKey || !('checking' in current.preview) || current.preview.checking === checking) {
                  return current;
                }
                return { fileKey, preview: { ...media, checking } };
              });
            } else {
              setPreview(status);
            }
          },
        };
        setPreview(media);
      } else {
        setPreview(result);
      }
    }).catch(showRequestError);

    return () => {
      controller.abort();
      if (imageUrl) URL.revokeObjectURL(imageUrl);
    };
  }, [fileKey, path, spaceId]);

  return loaded?.fileKey === fileKey ? loaded.preview : { kind: 'loading' };
}

function FilePreviewContent({ preview, fileName, fileNameId }: { preview: Exclude<LoadedPreview, {kind: 'video'}>; fileName: string; fileNameId: string }) {
  const { t } = useTranslation();
  const [imageFailed, setImageFailed] = useState(false);
  let content;

  switch (preview.kind) {
    case 'loading':
      content = <PreviewLoading />;
      break;
    case 'image':
      content = imageFailed
        ? <PreviewRenderError />
        : <img className="file-preview-image" src={preview.url} alt={fileName} onError={() => setImageFailed(true)} />;
      break;
    case 'pdf':
      content = <Suspense fallback={<PreviewLoading />}><PdfPreview url={preview.url} /></Suspense>;
      break;
    case 'text':
      content = <TextPages first={preview} />;
      break;
    case 'audio':
      content = <MediaPreview {...preview} />;
      break;
    default:
      content = <p className="file-preview-status" role="status">{t(`filePreview.${preview.kind}`)}</p>;
  }

  return <div className="file-preview-body" role="region" aria-labelledby={fileNameId} tabIndex={0}>{content}</div>;
}

export default function FilePreview({ file, spaceId, mobile, previous, next, onNavigate, onClose, onDownload, location }: FilePreviewProps) {
  const { t } = useTranslation();
  const { token } = theme.useToken();
  const fileNameId = useId();
  const locationId = useId();
  const dialogRef = useRef<HTMLDialogElement>(null);
  const closeButtonRef = useRef<HTMLButtonElement>(null);
  const fileKey = JSON.stringify([spaceId, file.path, file.modTime, file.size]);
  const preview = usePreviewRequest(spaceId, file.path, fileKey);
  const video = preview.kind === 'video';
  const openingVideo = preview.kind === 'loading' && getFileCategory(file.name) === 'video';
  const modal = mobile || video || openingVideo;
  const checkingMedia = 'checking' in preview && preview.checking;
  const canDownload = ['image', 'pdf', 'text', 'audio', 'video', 'unsupported', 'tooLarge', 'mediaError', 'toolsUnavailable'].includes(preview.kind);

  useLayoutEffect(() => {
    const dialog = dialogRef.current;
    dialog?.showModal();
    closeButtonRef.current?.focus({ preventScroll: true });
    return () => dialog?.close();
  }, [modal, video]);

  const colors = {
    '--file-preview-bg': token.colorBgContainer,
    '--file-preview-stage': token.colorBgLayout,
    '--file-preview-text': token.colorText,
    '--file-preview-border': token.colorBorderSecondary,
    '--file-preview-muted': token.colorTextSecondary,
  } as CSSProperties;

  const videoHeading = (
    <header className="video-heading">
      <button ref={closeButtonRef} type="button" aria-label={t('filePreview.close')}
        title={t('filePreview.close')} onClick={onClose}><ArrowLeftOutlined /></button>
      <h2 id={fileNameId} title={file.name}><bdi>{file.name}</bdi></h2>
    </header>
  );

  const panel = (
    <div
      className="file-preview-panel"
      data-selection-exclude="true"
      onClick={(event) => event.stopPropagation()}
      onContextMenu={(event) => event.stopPropagation()}
      onKeyDown={(event) => {
        if (event.defaultPrevented || event.altKey || event.ctrlKey || event.metaKey || event.shiftKey) return;
        const file = event.key === 'ArrowLeft' ? previous : event.key === 'ArrowRight' ? next : undefined;
        if (!file) return;
        const target = event.target;
        if (!(target instanceof Element) || !event.currentTarget.contains(target)) return;
        if (target.closest('input, textarea, select, [contenteditable]:not([contenteditable="false"]), audio, video')) return;
        event.preventDefault();
        event.stopPropagation();
        onNavigate(file.path);
      }}
    >
      {preview.kind === 'video' ? (
        <MediaPreview key={fileKey} {...preview}
          heading={videoHeading}
          fileActions={<div className="video-file-actions">
            <button disabled={!previous} onClick={() => previous && onNavigate(previous.path)}>{t('filePreview.previous')}</button>
            <button disabled={!next} onClick={() => next && onNavigate(next.path)}>{t('filePreview.next')}</button>
            <button disabled={checkingMedia} onClick={onDownload}>{t('folderContent.download')}</button>
            {location && <button title={location.label} onClick={location.onOpenFolder}>{t('filePreview.openFolderLocation')}</button>}
          </div>}
        />
      ) : openingVideo ? <>{videoHeading}<PreviewLoading /></> : <>
      <header className="file-preview-header">
        <div className="file-preview-heading">
          <Tooltip title={t('filePreview.close')} trigger={['hover', 'focus']} getPopupContainer={(node) => node.parentElement!}>
            <Button
              ref={closeButtonRef}
              type="text"
              icon={<ArrowLeftOutlined aria-hidden />}
              aria-label={t('filePreview.close')}
              onClick={onClose}
            />
          </Tooltip>
          <h2 id={fileNameId} className="file-preview-name" aria-live="polite" title={file.name}><bdi>{file.name}</bdi></h2>
          <div className="file-preview-actions">
            {(canDownload || preview.kind === 'loading') && (
              <Button icon={<DownloadOutlined aria-hidden />} onClick={onDownload} disabled={!canDownload || checkingMedia}>
                {t('folderContent.download')}
              </Button>
            )}
          </div>
        </div>
        <div className="file-preview-filebar">
          <div className="file-preview-navigation">
            <Tooltip title={t('filePreview.previous')} trigger={['hover', 'focus']} getPopupContainer={(node) => node.parentElement!}>
              <Button
                type="text"
                icon={<LeftOutlined aria-hidden />}
                aria-label={t('filePreview.previous')}
                aria-disabled={!previous}
                onClick={previous ? () => onNavigate(previous.path) : undefined}
              />
            </Tooltip>
            <Tooltip title={t('filePreview.next')} trigger={['hover', 'focus']} getPopupContainer={(node) => node.parentElement!}>
              <Button
                type="text"
                icon={<RightOutlined aria-hidden />}
                aria-label={t('filePreview.next')}
                aria-disabled={!next}
                onClick={next ? () => onNavigate(next.path) : undefined}
              />
            </Tooltip>
          </div>
        </div>
        {location && (
          <div className="file-preview-location">
            <bdi id={locationId} className="file-preview-location-label" title={location.label} aria-live="polite">
              {location.label}
            </bdi>
            <Button
              type="text"
              icon={<FolderOpenOutlined aria-hidden />}
              aria-describedby={locationId}
              onClick={location.onOpenFolder}
            >
              {t('filePreview.openFolderLocation')}
            </Button>
          </div>
        )}
      </header>
      <FilePreviewContent
        key={fileKey}
        preview={preview}
        fileName={file.name}
        fileNameId={fileNameId}
      />
      </>}
    </div>
  );

  if (modal) {
    return createPortal(
      <dialog
        ref={dialogRef}
        className={video || openingVideo ? "file-preview-dialog video-dialog" : "file-preview-dialog"}
        onKeyDown={event => { if (event.key === 'Escape') event.stopPropagation(); }}
        aria-labelledby={fileNameId}
        aria-modal="true"
        style={colors}
        onDragEnter={(event) => event.stopPropagation()}
        onDragLeave={(event) => event.stopPropagation()}
        onDragOver={(event) => {
          event.preventDefault();
          event.stopPropagation();
        }}
        onDrop={(event) => {
          event.preventDefault();
          event.stopPropagation();
        }}
        onCancel={(event) => {
          event.preventDefault();
          onClose();
        }}
      >
        {panel}
      </dialog>,
      document.body,
    );
  }

  return <article className="file-viewer" aria-labelledby={fileNameId} style={colors}>{panel}</article>;
}
