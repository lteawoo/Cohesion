import { useEffect, type RefObject } from 'react';

// Move only automatically positioned cues; authored VTT positions stay intact.
export function useSubtitleClearance(player: RefObject<HTMLDivElement | null>, active: boolean, trackKey: string | undefined, source: string | number) {
  useEffect(() => {
    const root = player.current;
    const video = root?.querySelector('video');
    const element = video?.querySelector('track');
    const controls = root?.querySelector('.video-controls');
    if (!active || !video || !element || !controls) return;
    const moved = new Map<VTTCue, VTTCue['lineAlign']>();
    const restore = (cue: VTTCue, align: VTTCue['lineAlign']) => {
      moved.delete(cue);
      cue.line = 'auto';
      cue.snapToLines = true;
      cue.lineAlign = align;
    };
    const position = () => {
      const height = Math.min(video.clientHeight, video.clientWidth * video.videoHeight / video.videoWidth);
      if (!(height > 0)) return;
      const overlap = video.getBoundingClientRect().bottom - controls.getBoundingClientRect().top - (video.clientHeight - height) / 2;
      const activeCues = new Set(Array.from(element.track.activeCues ?? []) as VTTCue[]);
      for (const [cue, align] of moved) {
        if (!activeCues.has(cue) || overlap <= 0) restore(cue, align);
      }
      if (overlap <= 0) return;
      for (const cue of activeCues) {
        if (!moved.has(cue)) {
          if (cue.line !== 'auto' || !cue.snapToLines || cue.vertical) continue;
          moved.set(cue, cue.lineAlign);
          cue.snapToLines = false;
          cue.lineAlign = 'end';
        }
        // Reserve the caption's line box too on engines that anchor at its top.
        const textHeight = height * 0.065 * cue.text.split('\n').length;
        const line = Math.max(5, Math.floor(100 * (1 - (overlap + textHeight + 8) / height)));
        if (cue.line !== line) cue.line = line;
      }
    };
    const observer = new ResizeObserver(position);
    observer.observe(video);
    observer.observe(controls);
    element.track.addEventListener('cuechange', position);
    element.addEventListener('load', position);
    position();
    return () => {
      observer.disconnect();
      element.track.removeEventListener('cuechange', position);
      element.removeEventListener('load', position);
      for (const [cue, align] of moved) restore(cue, align);
    };
  }, [player, active, trackKey, source]);
}
