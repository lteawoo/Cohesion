import { useCallback } from 'react';
import { useTranslation } from 'react-i18next';
import { getSessionRefreshVersion } from '@/api/client';
import { checkMediaPreview } from '@/api/filePreview';
import type { MediaFilePreview, MediaPreviewFailure } from '@/api/filePreview';

function isPositionBuffered(media: HTMLMediaElement): boolean {
  const { buffered, currentTime } = media;
  for (let index = 0; index < buffered.length; index++) {
    if (buffered.start(index) <= currentTime && currentTime <= buffered.end(index)) return true;
  }
  return false;
}

export type MediaPreviewStatus = 'ready' | 'checking' | MediaPreviewFailure;

export type PlayablePreview = MediaFilePreview & {
  checking: boolean;
  onStatus: (status: MediaPreviewStatus) => void;
};

export default function MediaPreview({ kind, url, onStatus }: PlayablePreview) {
  const { t } = useTranslation();
  const attachMedia = useCallback((media: HTMLMediaElement | null) => {
    if (!media) return;

    const controller = new AbortController();
    let sessionAtLoad = getSessionRefreshVersion();
    let pendingCheck = false;
    let mediaFailed = false;
    let retrying = false;
    let suspended = false;
    let wantsPlayback = false;
    let position = 0;
    let restorePosition: number | undefined;
    let waitingAt: number | undefined;

    const onReady = () => {
      // A browser can report a seek complete before the new range is buffered.
      if (mediaFailed || media.seeking || restorePosition !== undefined || !isPositionBuffered(media)) return;
      position = media.currentTime;
      waitingAt = undefined;
      retrying = false;
    };
    const onPlay = () => { wantsPlayback = true; };
    const onPause = () => {
      if (!media.error && restorePosition === undefined) wantsPlayback = false;
    };
    const rememberPosition = () => { position = media.currentTime; };
    const onMetadata = () => {
      if (restorePosition === undefined) return;
      if (restorePosition > 0) {
        media.currentTime = Math.min(restorePosition, media.duration);
      }
      restorePosition = undefined;
      if (wantsPlayback) void media.play().catch(() => {});
    };
    const suspendForRefresh = () => {
      if (controller.signal.aborted) return;
      // WebKit can immediately retry the expired request until the source is detached.
      suspended = true;
      restorePosition ??= media.currentTime || position;
      onStatus('checking');
      media.removeAttribute('src');
      media.load();
    };

    const diagnose = async () => {
      if (pendingCheck) return;
      pendingCheck = true;
      try {
        const status = await checkMediaPreview(url, controller.signal, suspendForRefresh);
        if (controller.signal.aborted) return;
        if (status.kind !== 'ready') {
          if (status.kind !== 'error' || mediaFailed || suspended) onStatus(status);
          return;
        }
        const currentSession = getSessionRefreshVersion();
        if ((mediaFailed || suspended || waitingAt !== undefined) && !retrying && currentSession !== sessionAtLoad) {
          // The native request retains the access cookie it was sent with.
          sessionAtLoad = currentSession;
          retrying = true;
          restorePosition ??= media.currentTime || position;
          mediaFailed = false;
          onStatus('ready');
          if (suspended) {
            suspended = false;
            media.src = url;
          } else {
            media.load();
          }
        } else if (mediaFailed || suspended) {
          onStatus({ kind: 'mediaError' });
        }
      } catch {
        if ((mediaFailed || suspended) && !controller.signal.aborted) onStatus({ kind: 'error' });
      } finally {
        pendingCheck = false;
      }
    };

    const onError = () => {
      if (suspended) return;
      mediaFailed = true;
      onStatus('checking');
      void diagnose();
    };
    const onStall = () => {
      if (suspended || mediaFailed || waitingAt === media.currentTime || isPositionBuffered(media)) return;
      waitingAt = media.currentTime;
      void diagnose();
    };
    const onSeeking = () => {
      rememberPosition();
      onStall();
    };

    const listeners = {
      error: onError,
      loadedmetadata: onMetadata,
      play: onPlay,
      pause: onPause,
      ended: onPause,
      timeupdate: rememberPosition,
      seeking: onSeeking,
      waiting: onStall,
      stalled: onStall,
      seeked: onReady,
      playing: onReady,
      canplay: onReady,
      progress: onReady,
    };
    for (const [event, listener] of Object.entries(listeners)) media.addEventListener(event, listener);
    onStatus('ready');
    media.src = url;
    return () => {
      controller.abort();
      for (const [event, listener] of Object.entries(listeners)) media.removeEventListener(event, listener);
      media.pause();
      media.removeAttribute('src');
      media.load();
    };
  }, [onStatus, url]);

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
      />
    </div>
  );
}
