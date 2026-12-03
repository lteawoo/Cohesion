import { act, render } from '@testing-library/react';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { apiFetch } from '@/api/client';
import { VideoThumbnail } from './VideoThumbnail';

vi.mock('@/api/client', () => ({ apiFetch: vi.fn() }));

let notifyVisibility: (visible: boolean) => void;
const revoked = vi.fn();
const file = { spaceId: 4, path: '/trip/Part #1.mkv', name: 'Part #1.mkv', modified: '2026-12-03T10:00:00Z', size: 1024 };
const poster = () => new Response('poster', { headers: { 'Content-Type': 'image/jpeg' } });

beforeEach(() => {
  vi.stubGlobal('IntersectionObserver', class {
    constructor(callback: (entries: { isIntersecting: boolean }[]) => void) {
      notifyVisibility = visible => callback([{ isIntersecting: visible }]);
    }
    observe() {}
    disconnect() {}
  });
  vi.stubGlobal('URL', Object.assign(class extends URL {}, { createObjectURL: () => 'blob:poster', revokeObjectURL: revoked }));
});
afterEach(() => { vi.resetAllMocks(); vi.unstubAllGlobals(); vi.useRealTimers(); });

it('loads only in view and releases a poster when the file changes', async () => {
  vi.mocked(apiFetch).mockResolvedValueOnce(poster()).mockResolvedValueOnce(poster());
  const view = render(<VideoThumbnail {...file} />);
  expect(apiFetch).not.toHaveBeenCalled();
  act(() => notifyVisibility(true));
  expect(await view.findByRole('img', { name: file.name })).toBeTruthy();
  const first = new URL(String(vi.mocked(apiFetch).mock.calls[0][0]), 'https://example.test');
  expect(first.searchParams.get('path')).toBe('trip/Part #1.mkv');
  view.rerender(<VideoThumbnail {...file} size={2048} />);
  expect(revoked).toHaveBeenCalledWith('blob:poster');
  expect(view.queryByRole('img', { name: file.name })).toBeNull();
  act(() => notifyVisibility(true));
  await vi.waitFor(() => expect(apiFetch).toHaveBeenCalledTimes(2));
  expect(String(vi.mocked(apiFetch).mock.calls[1][0])).toContain('size=2048');
});

it('polls pending visible work and retries failed items after an explicit space retry', async () => {
  vi.useFakeTimers();
  vi.mocked(apiFetch).mockResolvedValueOnce(new Response(null, { status: 202 }))
    .mockResolvedValueOnce(new Response(null, { status: 415 })).mockResolvedValueOnce(poster());
  const view = render(<VideoThumbnail {...file} />);
  await act(async () => notifyVisibility(true));
  await act(async () => vi.advanceTimersByTimeAsync(2_000));
  await act(async () => vi.advanceTimersByTimeAsync(60_000));
  expect(apiFetch).toHaveBeenCalledTimes(2);
  await act(async () => { window.dispatchEvent(new CustomEvent('cohesion:library-retry', { detail: file.spaceId })); });
  expect(view.getByRole('img', { name: file.name }).getAttribute('src')).toBe('blob:poster');
});
