import { useEffect, useState, type RefObject } from 'react';

/** Keep the controls visible while interacting, even if the interaction outlasts the timer. */
export function useMobileVideoOverlay(player: RefObject<HTMLDivElement | null>, enabled: boolean, menuOpen: boolean, source: string | number) {
  const [visible, setVisible] = useState(true);
  useEffect(() => {
    const root = player.current;
    const video = root?.querySelector('video');
    if (!enabled || !root || !video) return;
    let timer: number | undefined;
    let pressing = false;
    let keyboard = false;
    let picker = false;
    let surfaceWasHidden: boolean | undefined;
    const controls = root.querySelector('.video-controls');
    const reveal = () => {
      window.clearTimeout(timer);
      setVisible(true);
      if (!video.paused && !video.ended && !menuOpen && !pressing && !keyboard && !picker) {
        timer = window.setTimeout(() => setVisible(false), 3000);
      }
    };
    const tap = () => {
      if (menuOpen || video.paused) return reveal();
      window.clearTimeout(timer);
      const show = surfaceWasHidden;
      surfaceWasHidden = undefined;
      setVisible(previous => show ?? !previous);
      timer = window.setTimeout(() => setVisible(false), 3000);
    };
    const down = (event: PointerEvent) => {
      surfaceWasHidden = event.target === video ? root.dataset.controlsVisible === 'false' : undefined;
      pressing = true;
      keyboard = false;
      picker = event.target instanceof HTMLSelectElement;
      window.clearTimeout(timer);
      if (event.target !== video) setVisible(true);
    };
    const up = (event: PointerEvent) => {
      if (!pressing) return;
      pressing = false;
      if (event.target !== video || event.type === 'pointercancel') reveal();
    };
    const focus = (event: FocusEvent) => {
      keyboard = event.target instanceof Element && event.target.matches(':focus-visible') && !pressing;
      reveal();
    };
    const blur = (event: FocusEvent) => {
      if (event.relatedTarget instanceof Node && controls?.contains(event.relatedTarget)) return;
      keyboard = picker = false;
      reveal();
    };
    const change = () => { picker = false; reveal(); };
    const key = () => { keyboard = true; reveal(); };
    const abort = new AbortController();
    const options = { signal: abort.signal };
    video.addEventListener('click', tap, options);
    for (const event of ['playing', 'pause', 'ended', 'loadedmetadata']) video.addEventListener(event, reveal, options);
    root.addEventListener('pointerdown', down, options);
    window.addEventListener('pointerup', up, options);
    window.addEventListener('pointercancel', up, options);
    root.addEventListener('focusin', focus, options);
    root.addEventListener('focusout', blur, options);
    controls?.addEventListener('keydown', key, options);
    controls?.addEventListener('change', change, options);
    reveal();
    return () => { abort.abort(); window.clearTimeout(timer); };
  }, [enabled, menuOpen, player, source]);
  return !enabled || menuOpen || visible;
}
