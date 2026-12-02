import { act, render } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import { fetchTextPage } from '@/api/filePreview';
import TextViewer from './TextViewer';

vi.mock('@/api/filePreview', () => ({ fetchTextPage: vi.fn() }));
vi.mock('react-i18next', async (importOriginal) => ({
  ...await importOriginal<typeof import('react-i18next')>(),
  useTranslation: () => ({ t: (key: string) => key }),
}));

const first = { kind: 'text' as const, text: '  <tag>first section</tag>\n    end', next: '/preview?offset=1' };

afterEach(() => vi.resetAllMocks());

it('preserves plain text and reading settings when changing sections', async () => {
  const second = 'second section';
  vi.mocked(fetchTextPage).mockResolvedValue({ kind: 'text', text: second });
  const view = render(<TextViewer first={first} />);
  const reader = view.getByRole('region', { name: 'filePreview.textContent' });
  const wrap = view.getByRole('button', { name: 'filePreview.textWrap' });
  const previous = view.getByRole('button', { name: 'filePreview.previousText' });
  const next = view.getByRole('button', { name: 'filePreview.moreText' });
  const text = reader.querySelector('pre')!;
  expect(text.textContent).toBe(first.text);
  expect(text.children).toHaveLength(0);
  expect(previous.getAttribute('aria-disabled')).toBe('true');

  act(() => wrap.click());
  act(() => view.getByRole('button', { name: 'filePreview.textFontLarger' }).click());
  reader.scrollTop = 100;
  reader.scrollLeft = 150;
  act(() => next.click());
  await view.findByText(second);

  expect(fetchTextPage).toHaveBeenCalledWith(first.next, expect.any(AbortSignal));
  expect(wrap.getAttribute('aria-pressed')).toBe('false');
  expect(text.dataset.wrap).toBe('false');
  expect(text.style.fontSize).toBe('16px');
  expect(reader.scrollTop).toBe(0);
  expect(reader.scrollLeft).toBe(0);
  expect(next.getAttribute('aria-disabled')).toBe('true');
  expect(view.getByRole('status', { name: 'filePreview.textSection' }).textContent).toBe('2');

  act(() => previous.click());
  expect(text.textContent).toBe(first.text);
  expect(text.style.fontSize).toBe('16px');
  expect(fetchTextPage).toHaveBeenCalledTimes(1);
});

it('keeps the current section after a fetch error and aborts a retry on close', async () => {
  let completeRetry!: (result: Awaited<ReturnType<typeof fetchTextPage>>) => void;
  vi.mocked(fetchTextPage)
    .mockResolvedValueOnce({ kind: 'forbidden' })
    .mockReturnValueOnce(new Promise((resolve) => { completeRetry = resolve; }));
  const view = render(<TextViewer first={first} />);
  const next = view.getByRole('button', { name: 'filePreview.moreText' });

  act(() => next.click());
  const alert = await view.findByRole('alert');
  expect(alert.textContent).toBe('filePreview.forbidden');
  expect(view.container.querySelector('pre')?.textContent).toBe(first.text);

  act(() => {
    next.click();
    next.click();
  });
  expect(fetchTextPage).toHaveBeenCalledTimes(2);
  const signal = vi.mocked(fetchTextPage).mock.calls[1][1];
  view.unmount();
  expect(signal.aborted).toBe(true);
  await act(async () => completeRetry({ kind: 'text', text: 'late response' }));
});
