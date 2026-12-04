import { useLayoutEffect, type RefObject } from 'react';

const saveIntervalMs = 10_000;

// All renditions expose the original video's timeline, including HLS playlists.
export function useVideoProgress(
  container: RefObject<HTMLDivElement | null>,
  initialSeconds: number,
  save?: (seconds: number, duration: number) => void,
) {
  useLayoutEffect(() => {
    const root = container.current;
    if (!root || !save) return;
    const write = save;
    let activeMedia: HTMLVideoElement | null = null;
    let lastSaved = initialSeconds;
    let lastWrite = Date.now();
    let pending: { position: number; total: number } | undefined;

    function flush() {
      if (pending && pending.position !== lastSaved) {
        write(pending.position, pending.total);
        lastWrite = Date.now();
        lastSaved = pending.position;
      }
      pending = undefined;
    }

    function onMetadata(event: Event) {
      if (event.target instanceof HTMLVideoElement) activeMedia = event.target;
    }

    function track(event: Event) {
      const el = event.target;
      if (!(el instanceof HTMLVideoElement) || el !== activeMedia || !Number.isFinite(el.duration) || el.duration <= 0 ||
          !Number.isFinite(el.currentTime) || el.readyState < HTMLMediaElement.HAVE_METADATA || el.error) return;
      const ended = el.ended || event.type === 'ended';
      const position = ended ? 0 : Math.max(0, Math.min(el.currentTime, el.duration));
      if (!ended && (el.seeking || position >= el.duration)) return;
      pending = { position, total: el.duration };
      if (ended || event.type === 'pause' || event.type === 'seeked' || Date.now() - lastWrite >= saveIntervalMs) flush();
    }

    const onHidden = () => { if (document.hidden) flush(); };
    const events = ['timeupdate', 'pause', 'seeked', 'ended'] as const;
    root.addEventListener('loadedmetadata', onMetadata, true);
    for (const name of events) root.addEventListener(name, track, true);
    document.addEventListener('visibilitychange', onHidden);
    window.addEventListener('pagehide', flush);
    return () => {
      root.removeEventListener('loadedmetadata', onMetadata, true);
      for (const name of events) root.removeEventListener(name, track, true);
      document.removeEventListener('visibilitychange', onHidden);
      window.removeEventListener('pagehide', flush);
      flush();
    };
  }, [container, initialSeconds, save]);
}
