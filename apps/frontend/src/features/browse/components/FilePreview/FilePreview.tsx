import { ArrowLeftOutlined, DownloadOutlined, FolderOpenOutlined, LeftOutlined, RightOutlined } from '@ant-design/icons';
import { Tooltip, Spin, theme } from 'antd';
import { lazy, Suspense, useCallback, useEffect, useId, useLayoutEffect, useRef, useState } from 'react';
import type { CSSProperties, ReactNode } from 'react';
import { createPortal } from 'react-dom';
import { useTranslation } from 'react-i18next';
import { useViewerProgress } from '../../hooks/useFileProgress';
import { recordFileOpen } from '@/api/recordFileOpen';
import { fetchFilePreview } from '@/api/filePreview';
import type { FilePreviewResult, MediaFilePreview } from '@/api/filePreview';
import { getFileCategory, hasAudioArtwork, supportsFileProgress } from '../../utils/fileTypeUtils';
import type { FileNode } from '../../types';
import MediaPreview from './QualityPlayer';
import AudioArtwork from './AudioArtwork';
import type { PlayablePreview } from './MediaPreview';
import TextViewer from './TextViewer';
import ImageViewer from './ImageViewer';
import ComicReader from './ComicReader';
import './filePreview.css';

const PdfPreview = lazy(() => import('./PdfPreview').catch(() => ({ default: PreviewRenderError })));

type LoadedPreview = Exclude<FilePreviewResult, { kind: 'image' } | MediaFilePreview>
  | { kind: 'image'; url: string }
  | PlayablePreview
  | { kind: 'loading' | 'mediaError' };

interface FilePreviewProps {
  file: FileNode;
  spaceId: number;
  previous?: FileNode;
  next?: FileNode;
  onNavigate: (path: string) => void;
  onClose: () => void;
  onDownload: () => void;
  location?: { label: string; onOpenFolder: () => void };
}

function ViewerAction({ label, icon, onClick, disabled, unavailable }: {
  label: string;
  icon: ReactNode;
  onClick: () => void;
  disabled?: boolean;
  unavailable?: boolean;
}) {
  return <Tooltip title={label} getPopupContainer={node => node.parentElement!} trigger={['hover', 'focus']}>
    <button type="button" aria-label={label} disabled={disabled} aria-disabled={unavailable}
      onClick={unavailable ? undefined : onClick}>{icon}</button>
  </Tooltip>;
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
        const { profile } = result;
        if (profile && !profile.compatible && !profile.qualities.length &&
          !(profile.originalMime && document.createElement(result.kind).canPlayType(profile.originalMime))) {
          setPreview({ kind: 'toolsUnavailable' });
          return;
        }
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

interface FilePreviewContentProps {
  preview: Exclude<LoadedPreview, PlayablePreview>;
  fileName: string;
  fileNameId: string;
  onOpened: () => void;
  initialPage: number;
  onPageRead: (page: number, pages: number) => void;
}

function FilePreviewContent({ preview, fileName, fileNameId, onOpened, initialPage, onPageRead }: FilePreviewContentProps) {
  const { t } = useTranslation();
  let content;

  switch (preview.kind) {
    case 'loading':
      content = <PreviewLoading />;
      break;
    case 'image':
      content = <ImageViewer key={preview.url} url={preview.url} fileName={fileName} onOpened={onOpened} />;
      break;
    case 'comic':
      content = <ComicReader initialPage={initialPage} onPageRead={onPageRead} preview={preview} fileName={fileName} onOpened={onOpened} />;
      break;
    case 'pdf':
      content = <Suspense fallback={<PreviewLoading />}><PdfPreview initialPage={initialPage} onPageRead={onPageRead} url={preview.url} onOpened={onOpened} /></Suspense>;
      break;
    case 'text':
      content = <TextViewer first={preview} />;
      break;
    default:
      content = <p className="file-preview-status" role="status">{t(`filePreview.${preview.kind}`)}</p>;
  }

  return <div className={`file-preview-body file-preview-body--${preview.kind}`} role="region" aria-labelledby={fileNameId}>{content}</div>;
}

export default function FilePreview({ file, spaceId, previous, next, onNavigate, onClose, onDownload, location }: FilePreviewProps) {
  const { t } = useTranslation();
  const { token } = theme.useToken();
  const fileNameId = useId();
  const dialogRef = useRef<HTMLDialogElement>(null);
  const closeButtonRef = useRef<HTMLButtonElement>(null);
  const fileKey = JSON.stringify([spaceId, file.path, file.modTime, file.size]);
  const preview = usePreviewRequest(spaceId, file.path, fileKey);
  const resumable = preview.kind === 'video' || preview.kind === 'pdf' || preview.kind === 'comic';
  const videoRevision = preview.kind === 'video' ? preview.revision ?? preview.profile?.revision : undefined;
  const { ready, initial, save } = useViewerProgress(spaceId, file,
    resumable || (preview.kind === 'loading' && supportsFileProgress(file.name)), videoRevision);
  const onPageRead = useCallback((page: number, pages: number) => {
    save('page', page === 1 ? 0 : page, pages);
  }, [save]);
  const onVideoProgress = useCallback((seconds: number, duration: number) => {
    save('video', seconds, duration);
  }, [save]);
  const recordedOpen = useRef(false);
  useLayoutEffect(() => { recordedOpen.current = false; }, [spaceId, file.path]);
  const onOpened = useCallback(() => {
    if (recordedOpen.current) return;
    recordedOpen.current = true;
    void recordFileOpen(spaceId, file.path).catch(() => {});
  }, [spaceId, file.path]);
  useEffect(() => {
    if (preview.kind === 'text') onOpened();
  }, [preview.kind, onOpened]);
  const isMedia = preview.kind === 'video' || preview.kind === 'audio';
  const openingMedia = preview.kind === 'loading' && ['audio', 'video'].includes(getFileCategory(file.name));
  const checkingMedia = 'checking' in preview && preview.checking;
  const canDownload = ['comic', 'image', 'pdf', 'text', 'audio', 'video', 'unsupported', 'tooLarge', 'mediaError', 'toolsUnavailable'].includes(preview.kind);

  useLayoutEffect(() => {
    const dialog = dialogRef.current;
    dialog?.showModal();
    return () => dialog?.close();
  }, []);

  useLayoutEffect(() => {
    closeButtonRef.current?.focus({ preventScroll: true });
  }, [isMedia, openingMedia, ready]);

  const colors = {
    '--file-preview-bg': token.colorBgContainer,
    '--file-preview-stage': token.colorBgLayout,
    '--file-preview-text': token.colorText,
    '--file-preview-border': token.colorBorderSecondary,
    '--file-preview-muted': token.colorTextSecondary,
  } as CSSProperties;

  const mediaTitle = <h2 id={fileNameId} title={file.name}><bdi>{file.name}</bdi></h2>;
  const mediaHeading = (
    <header className="video-heading">
      <button ref={closeButtonRef} type="button" aria-label={t('filePreview.close')}
        title={t('filePreview.close')} onClick={onClose}><ArrowLeftOutlined /></button>
      {preview.kind !== 'audio' && mediaTitle}
    </header>
  );

  const panel = (
    <div
      className="file-preview-panel"
      data-selection-exclude="true"
      onClick={(event) => event.stopPropagation()}
      onContextMenu={(event) => event.stopPropagation()}
      onKeyDown={(event) => {
        if (getFileCategory(file.name) === 'comic') return;
        if (event.defaultPrevented || event.altKey || event.ctrlKey || event.metaKey || event.shiftKey) return;
        const neighbor = event.key === 'ArrowLeft' ? previous : event.key === 'ArrowRight' ? next : undefined;
        if (!neighbor) return;
        const target = event.target;
        if (!(target instanceof Element) || !event.currentTarget.contains(target)) return;
        if (target.closest('input, textarea, select, [contenteditable]:not([contenteditable="false"]), audio, video')) return;
        event.preventDefault();
        event.stopPropagation();
        onNavigate(neighbor.path);
      }}
    >
      {isMedia && (!resumable || ready) ? (
        <MediaPreview key={fileKey} {...preview} onOpened={onOpened}
          resumeSeconds={initial?.kind === 'video' ? initial.position : 0}
          onVideoProgress={preview.kind === 'video' ? onVideoProgress : undefined}
          heading={mediaHeading}
          audioTitle={preview.kind === 'audio' ? mediaTitle : undefined}
          artwork={preview.kind === 'audio' && hasAudioArtwork(file.name)
            ? <AudioArtwork file={file} spaceId={spaceId} /> : undefined}
          fileActions={<div className="video-file-actions">
            <button disabled={!previous} onClick={() => previous && onNavigate(previous.path)}>{t('filePreview.previous')}</button>
            <button disabled={!next} onClick={() => next && onNavigate(next.path)}>{t('filePreview.next')}</button>
            <button disabled={checkingMedia} onClick={onDownload}>{t('folderContent.download')}</button>
            {location && <button title={location.label} onClick={location.onOpenFolder}>{t('filePreview.openFolderLocation')}</button>}
          </div>}
        />
      ) : openingMedia || preview.kind === 'video' ? <>{mediaHeading}<PreviewLoading /></> : <>
        <header className="file-preview-header">
          <button type="button" ref={closeButtonRef} title={t('filePreview.close')} aria-label={t('filePreview.close')} onClick={onClose}>
            <ArrowLeftOutlined />
          </button>
          <div className="file-preview-heading">
            <h2 id={fileNameId} className="file-preview-name" title={file.name}><bdi>{file.name}</bdi></h2>
            {location && <small title={location.label}>{location.label}</small>}
          </div>
          {location && <ViewerAction label={t('filePreview.openFolderLocation')} onClick={location.onOpenFolder} icon={<FolderOpenOutlined />} />}
          {(canDownload || preview.kind === 'loading') && <ViewerAction label={t('folderContent.download')} disabled={!canDownload || checkingMedia} onClick={onDownload} icon={<DownloadOutlined />} />}
          <ViewerAction label={t('filePreview.previous')} unavailable={!previous} onClick={() => previous && onNavigate(previous.path)} icon={<LeftOutlined />} />
          <ViewerAction label={t('filePreview.next')} unavailable={!next} onClick={() => next && onNavigate(next.path)} icon={<RightOutlined />} />
        </header>
        <FilePreviewContent
          key={fileKey}
          preview={resumable && !ready ? { kind: 'loading' } : preview}
          initialPage={initial?.kind === 'page' ? initial.position : 1}
          onPageRead={onPageRead}
          fileName={file.name}
          fileNameId={fileNameId}
          onOpened={onOpened}
        />
      </>}
    </div>
  );

  return createPortal(
    <dialog
      ref={dialogRef}
      className={isMedia || openingMedia ? "file-preview-dialog video-dialog" : "file-preview-dialog"}
      onKeyDown={event => {
        if (event.key !== 'Escape') return;
        event.stopPropagation();
        if (event.defaultPrevented || document.fullscreenElement) return;
        event.preventDefault();
        onClose();
      }}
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
