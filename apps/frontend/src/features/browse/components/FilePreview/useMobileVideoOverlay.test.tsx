import { act, render } from '@testing-library/react';
import { useRef } from 'react';
import { afterEach, expect, it, vi } from 'vitest';
import { useMobileVideoOverlay } from './useMobileVideoOverlay';

function Player() {
  const ref = useRef<HTMLDivElement>(null);
  const visible = useMobileVideoOverlay(ref, true, false, 'original');
  return <div ref={ref} data-testid="player" data-visible={visible}>
    <video /><div className="video-controls"><input type="range" /></div>
  </div>;
}

afterEach(() => vi.useRealTimers());

it('keeps the overlay open throughout a drag and restarts its timer on release', () => {
  vi.useFakeTimers();
  const view = render(<Player />);
  const player = view.getByTestId('player');
  const video = player.querySelector('video')!;
  Object.defineProperty(video, 'paused', { value: false });
  act(() => video.dispatchEvent(new Event('playing')));
  act(() => view.getByRole('slider').dispatchEvent(new Event('pointerdown', { bubbles: true })));
  act(() => vi.advanceTimersByTime(3500));
  expect(player.dataset.visible).toBe('true');
  act(() => window.dispatchEvent(new Event('pointerup')));
  act(() => vi.advanceTimersByTime(3000));
  expect(player.dataset.visible).toBe('false');
  act(() => video.click());
  expect(player.dataset.visible).toBe('true');
});
