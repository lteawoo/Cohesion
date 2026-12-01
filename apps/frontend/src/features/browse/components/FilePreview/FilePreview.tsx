import { CloseOutlined, DownloadOutlined, FolderOpenOutlined, LeftOutlined, RightOutlined } from '@ant-design/icons';
import { Button, Spin, theme } from 'antd';
import { lazy, Suspense, useCallback, useEffect, useId, useLayoutEffect, useRef, useState } from 'react';
import type { CSSProperties } from 'react';
import { createPortal } from 'react-dom';
import { useTranslation } from 'react-i18next';
import { fetchFilePreview, fetchMediaPreviewError } from '@/api/filePreview';
import type { FilePreviewResult, MediaFilePreview } from '@/api/filePreview';
import type { FileNode } from '../../types';
import './filePreview.css';

const PdfPreview = lazy(() => import('./PdfPreview').catch(() => ({ default: PreviewRenderError })));

type PlayablePreview = MediaFilePreview & { onError: () => void };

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
    let mediaFailed = false;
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
        setPreview({ ...result, onError: () => {
          if (controller.signal.aborted || mediaFailed) return;
          mediaFailed = true;
          setPreview({ kind: 'loading' });
          fetchMediaPreviewError(result.url, controller.signal).then((failure) => {
            if (!controller.signal.aborted) setPreview(failure);
          }).catch(showRequestError);
        } });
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

function MediaPreview({ kind, url, onError }: PlayablePreview) {
  const { t } = useTranslation();
  const attachMedia = useCallback((media: HTMLMediaElement | null) => {
    if (!media) return;
    media.src = url;
    return () => {
      media.pause();
      media.removeAttribute('src');
      media.load();
    };
  }, [url]);

  const Player = kind === 'audio' ? 'audio' : 'video';
  return (
    <div className="file-preview-media">
      <Player
        ref={attachMedia}
        aria-label={t(kind === 'audio' ? 'filePreview.audioPlayer' : 'filePreview.videoPlayer')}
        controls
        controlsList="nodownload"
        playsInline={kind === 'video' ? true : undefined}
        preload="metadata"
        onError={onError}
      />
    </div>
  );
}

function FilePreviewContent({ preview, fileName, fileNameId }: { preview: LoadedPreview; fileName: string; fileNameId: string }) {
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
      content = <Suspense fallback={<PreviewLoading />}><PdfPreview bytes={preview.bytes} /></Suspense>;
      break;
    case 'text':
      content = <pre className="file-preview-text" dir="auto">{preview.text}</pre>;
      break;
    case 'audio':
    case 'video':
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
  const titleId = useId();
  const fileNameId = useId();
  const locationId = useId();
  const dialogRef = useRef<HTMLDialogElement>(null);
  const closeButtonRef = useRef<HTMLButtonElement>(null);
  const fileKey = JSON.stringify([spaceId, file.path, file.modTime, file.size]);
  const preview = usePreviewRequest(spaceId, file.path, fileKey);
  const canDownload = ['image', 'pdf', 'text', 'audio', 'video', 'unsupported', 'tooLarge', 'mediaError'].includes(preview.kind);

  useLayoutEffect(() => {
    const dialog = dialogRef.current;
    dialog?.showModal();
    closeButtonRef.current?.focus({ preventScroll: true });
    return () => dialog?.close();
  }, [mobile]);

  const colors = {
    '--file-preview-bg': token.colorBgContainer,
    '--file-preview-stage': token.colorBgLayout,
    '--file-preview-text': token.colorText,
    '--file-preview-border': token.colorBorderSecondary,
    '--file-preview-muted': token.colorTextSecondary,
  } as CSSProperties;

  const panel = (
    <div
      className="file-preview-panel"
      data-selection-exclude="true"
      onClick={(event) => event.stopPropagation()}
      onContextMenu={(event) => event.stopPropagation()}
    >
      <header
        className="file-preview-header"
        onKeyDown={location ? (event) => {
          if (event.altKey || event.ctrlKey || event.metaKey || event.shiftKey) return;
          const target = event.key === 'ArrowLeft' ? previous : event.key === 'ArrowRight' ? next : undefined;
          if (!target) return;
          event.preventDefault();
          onNavigate(target.path);
        } : undefined}
      >
        <div className="file-preview-heading">
          <h2 id={titleId}>{t('filePreview.title')}</h2>
          <div className="file-preview-actions">
            {(canDownload || preview.kind === 'loading') && (
              <Button icon={<DownloadOutlined aria-hidden />} onClick={onDownload} disabled={!canDownload}>
                {t('folderContent.download')}
              </Button>
            )}
            <Button
              ref={closeButtonRef}
              type="text"
              icon={<CloseOutlined aria-hidden />}
              aria-label={t('filePreview.close')}
              title={t('filePreview.close')}
              onClick={onClose}
            />
          </div>
        </div>
        <div className="file-preview-filebar">
          <bdi id={fileNameId} className="file-preview-name" aria-live="polite" title={file.name}>{file.name}</bdi>
          <div className="file-preview-navigation">
            <Button
              type="text"
              icon={<LeftOutlined aria-hidden />}
              aria-label={t('filePreview.previous')}
              title={previous?.name ?? t('filePreview.previous')}
              aria-disabled={!previous}
              onClick={previous ? () => onNavigate(previous.path) : undefined}
            />
            <Button
              type="text"
              icon={<RightOutlined aria-hidden />}
              aria-label={t('filePreview.next')}
              title={next?.name ?? t('filePreview.next')}
              aria-disabled={!next}
              onClick={next ? () => onNavigate(next.path) : undefined}
            />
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
    </div>
  );

  if (mobile) {
    return createPortal(
      <dialog
        ref={dialogRef}
        className="file-preview-dialog"
        aria-labelledby={titleId}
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

  return <aside className="file-preview-sidebar" aria-labelledby={titleId} style={colors}>{panel}</aside>;
}
