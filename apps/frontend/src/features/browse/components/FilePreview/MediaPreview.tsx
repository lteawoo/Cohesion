import { useCallback, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { getSessionRefreshVersion } from '@/api/client';
import { checkMediaPreview } from '@/api/filePreview';
import type { MediaFilePreview, MediaPreviewFailure } from '@/api/filePreview';

const playbackBufferSeconds = 0.25;

function isPositionBuffered(media: HTMLMediaElement, secondsAhead = 0): boolean {
  const { buffered, currentTime, duration } = media;
  for (let index = 0; index < buffered.length; index++) {
    const end = buffered.end(index);
    const reachesEnd = Number.isFinite(duration) && duration > 0 && currentTime <= duration && end >= duration - 0.05;
    if (buffered.start(index) <= currentTime && (currentTime + secondsAhead < end || reachesEnd)) return true;
  }
  return false;
}

export type MediaPreviewStatus = 'ready' | 'checking' | MediaPreviewFailure;

export type PlayablePreview = MediaFilePreview & {
  checking: boolean;
  onStatus: (status: MediaPreviewStatus) => void;
};

export type PlaybackStart = { seconds: number; playing: boolean };

export function NativeMediaPreview({ kind, url, onStatus, start, children }: PlayablePreview & {
  start?: PlaybackStart;
  children?: ReactNode;
}) {
  const { t } = useTranslation();
  const attachMedia = useCallback((media: HTMLMediaElement | null) => {
    if (!media) return;

    const controller = new AbortController();
    let sessionAtLoad = getSessionRefreshVersion();
    let pendingCheck = false;
    let mediaFailed = false;
    let retrying = false;
    let suspended = false;
    let wantsPlayback = start?.playing ?? false;
    let position = 0;
    let restorePosition = start && (start.seconds > 0 || start.playing) ? start.seconds : undefined;
    let waitingAt: number | undefined;

    const onReady = () => {
      // A browser can report a seek complete before the new range is buffered.
      const secondsAhead = wantsPlayback ? playbackBufferSeconds : 0;
      if (mediaFailed || media.seeking || restorePosition !== undefined || !isPositionBuffered(media, secondsAhead)) return;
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
      if (restorePosition > 0 && Number.isFinite(media.duration) && media.duration > 0) {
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
      const failedAtStart = mediaFailed;
      let recheck = false;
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
        } else if (mediaFailed && !failedAtStart && !suspended) {
          // A stall probe may have succeeded before the native request failed.
          recheck = true;
        } else if (mediaFailed || suspended) {
          onStatus({ kind: 'mediaError' });
        }
      } catch {
        if ((mediaFailed || suspended) && !controller.signal.aborted) onStatus({ kind: 'error' });
      } finally {
        pendingCheck = false;
        if (recheck && !controller.signal.aborted) void diagnose();
      }
    };

    const onError = () => {
      if (suspended) return;
      mediaFailed = true;
      onStatus('checking');
      void diagnose();
    };
    const onStall = () => {
      if (suspended || mediaFailed || waitingAt !== undefined) return;
      if (media.currentTime + playbackBufferSeconds >= media.duration && isPositionBuffered(media, playbackBufferSeconds)) return;
      waitingAt = media.currentTime;
      void diagnose();
    };
    const onWaiting = () => {
      const secondsAhead = wantsPlayback ? playbackBufferSeconds : 0;
      if (!isPositionBuffered(media, secondsAhead)) onStall();
    };
    const onSeeking = () => {
      rememberPosition();
      if (waitingAt !== position) waitingAt = undefined;
      if (!isPositionBuffered(media)) onStall();
    };

    const listeners = {
      error: onError,
      loadedmetadata: onMetadata,
      play: onPlay,
      pause: onPause,
      ended: onPause,
      timeupdate: rememberPosition,
      seeking: onSeeking,
      waiting: onWaiting,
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
  }, [onStatus, start, url]);

  const Player = kind === 'audio' ? 'audio' : 'video';
  return (
    <div className="file-preview-media">
      <Player
        ref={attachMedia}
        aria-label={t(kind === 'audio' ? 'filePreview.audioPlayer' : 'filePreview.videoPlayer')}
        controlsList={kind === 'video' ? 'nodownload nofullscreen noplaybackrate' : undefined}
        playsInline={kind === 'video' ? true : undefined}
        preload="metadata"
      >{children}</Player>
    </div>
  );
}
