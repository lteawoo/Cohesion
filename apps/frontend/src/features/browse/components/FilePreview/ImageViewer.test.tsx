import { act, render } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, expect, it, vi } from 'vitest';
import ImageViewer from './ImageViewer';

vi.mock('react-i18next', () => ({ useTranslation: () => ({ t: (key: string) => key }) }));

afterEach(() => vi.unstubAllGlobals());

it('fits an image on load and restores its fitted size after changing zoom', async () => {
  vi.stubGlobal('ResizeObserver', class {
    private callback: ResizeObserverCallback;

    constructor(callback: ResizeObserverCallback) {
      this.callback = callback;
    }

    observe(target: Element) {
      if (!target.classList.contains('image-viewer-stage')) return;
      const entry = { contentRect: { width: 640, height: 480 } } as ResizeObserverEntry;
      this.callback([entry], this as unknown as ResizeObserver);
    }

    unobserve() {}

    disconnect() {}
  });

  const user = userEvent.setup();
  const view = render(<ImageViewer url="blob:sample" fileName="Sample.png" />);
  const image = view.getByRole<HTMLImageElement>('img', { name: 'Sample.png' });
  const zoomIn = view.getByRole<HTMLButtonElement>('button', { name: 'filePreview.imageZoomIn' });
  const zoomOut = view.getByRole('button', { name: 'filePreview.imageZoomOut' });
  const fit = view.getByRole('button', { name: 'filePreview.imageFit' });
  expect(zoomIn.disabled).toBe(true);

  Object.defineProperties(image, { naturalWidth: { value: 1200 }, naturalHeight: { value: 800 } });
  act(() => { image.dispatchEvent(new Event('load')); });
  expect(image.style.width).toBe('608px');
  expect(fit.getAttribute('aria-pressed')).toBe('true');

  await user.click(zoomIn);
  expect(view.getByRole('status').textContent).toBe('125%');
  expect(image.style.width).toBe('760px');
  expect(fit.getAttribute('aria-pressed')).toBe('false');

  await user.click(zoomOut);
  await user.click(zoomOut);
  expect(image.style.width).toBe('456px');

  await user.click(fit);
  expect(view.getByRole('status').textContent).toBe('100%');
  expect(image.style.width).toBe('608px');
});

it('shows a render error for an undecodable image', () => {
  const view = render(<ImageViewer url="blob:broken" fileName="Broken.png" />);
  const image = view.getByRole('img', { name: 'Broken.png' });
  act(() => { image.dispatchEvent(new Event('error')); });
  expect(view.getByRole('status').textContent).toBe('filePreview.renderError');
  expect(view.queryByRole('button', { name: 'filePreview.imageZoomIn' })).toBeNull();
});
