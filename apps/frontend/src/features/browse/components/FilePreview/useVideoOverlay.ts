import { useEffect, useState, type RefObject } from 'react';

/** Keep the controls visible while interacting, even if the interaction outlasts the timer. */
export function useVideoOverlay(player: RefObject<HTMLDivElement | null>, enabled: boolean, menuOpen: boolean, source: string | number) {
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
    const isSurface = (target: EventTarget | null) => target === video || (target instanceof Element && target.classList.contains('file-preview-media'));
    const tap = (event: MouseEvent) => {
      if (!isSurface(event.target)) return;
      if (menuOpen || video.paused) return reveal();
      window.clearTimeout(timer);
      const show = surfaceWasHidden;
      surfaceWasHidden = undefined;
      setVisible(previous => show ?? !previous);
      timer = window.setTimeout(() => setVisible(false), 3000);
    };
    const down = (event: PointerEvent) => {
      surfaceWasHidden = isSurface(event.target) ? root.dataset.controlsVisible === 'false' : undefined;
      pressing = true;
      keyboard = false;
      picker = event.target instanceof HTMLSelectElement;
      window.clearTimeout(timer);
      if (!isSurface(event.target)) setVisible(true);
    };
    const up = (event: PointerEvent) => {
      if (!pressing) return;
      pressing = false;
      if (!isSurface(event.target) || event.type === 'pointercancel') reveal();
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
    root.addEventListener('click', tap, options);
    for (const event of ['play', 'pause', 'ended']) video.addEventListener(event, reveal, options);
    root.addEventListener('pointermove', event => {
      if (event.pointerType === 'mouse' && (event.movementX || event.movementY)) reveal();
    }, options);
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
