import { act, render } from '@testing-library/react';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { apiFetch } from '@/api/client';
import { FileThumbnail } from './FileThumbnail';
import { VisibleThumbnails } from './visibleThumbnails';

vi.mock('@/api/client', () => ({ apiFetch: vi.fn() }));

let nodes: Element[];
let notify: (entries: { target: Element; isIntersecting: boolean }[]) => void;
const video = { spaceId: 4, path: '/trip/Part #1.mkv', name: 'Part #1.mkv', image: 'poster' as const, modified: '2026-12-03T10:00:00Z', size: 1024 };
const photo = { ...video, path: '/trip/Portrait.jpg', name: 'Portrait.jpg', image: 'thumb' as const };
const response = (ready: Record<string, string>) => Response.json({ ready });
function visible(value: boolean) {
  notify(nodes.map(target => ({ target, isIntersecting: value })));
}
function changed(spaceId: number) {
  window.dispatchEvent(new CustomEvent('cohesion:previews-changed', { detail: spaceId }));
}

beforeEach(() => {
  nodes = [];
  vi.stubGlobal('IntersectionObserver', class {
    constructor(callback: typeof notify) { notify = callback; }
    observe(node: Element) { nodes.push(node); }
    unobserve(node: Element) { nodes = nodes.filter(current => current !== node); }
    disconnect() { nodes = []; }
  });
});
afterEach(() => { vi.resetAllMocks(); vi.unstubAllGlobals(); vi.useRealTimers(); });

it('batches visible photos and videos by space and keeps missing tiles passive until a revision changes', async () => {
  vi.useFakeTimers();
  const registry = new VisibleThumbnails();
  const view = render(<><FileThumbnail registry={registry} {...video} /><FileThumbnail registry={registry} {...photo} /></>);
  vi.mocked(apiFetch).mockResolvedValueOnce(response({ 'trip/Portrait.jpg': 'p1' }));
  expect(apiFetch).not.toHaveBeenCalled();
  await act(async () => visible(true));
  expect(apiFetch).toHaveBeenCalledOnce();
  const [url, options] = vi.mocked(apiFetch).mock.calls[0];
  expect(url).toBe('/api/spaces/4/preview-status');
  expect(JSON.parse(String(options?.body)).paths).toEqual(['trip/Part #1.mkv', 'trip/Portrait.jpg']);
  expect(view.getByAltText(photo.name).getAttribute('src')).toContain('image=thumb');
  expect(view.queryByAltText(video.name)).toBeNull();

  await act(async () => { changed(9); await vi.advanceTimersByTimeAsync(60_000); });
  expect(apiFetch).toHaveBeenCalledOnce();
  vi.mocked(apiFetch).mockResolvedValueOnce(response({ 'trip/Part #1.mkv': 'v1', 'trip/Portrait.jpg': 'p2' }));
  await act(async () => { changed(4); changed(4); });
  expect(apiFetch).toHaveBeenCalledTimes(2);
  expect(view.getByAltText(photo.name).getAttribute('src')).toContain('version=p2');
  const src = new URL(view.getByAltText(video.name).getAttribute('src')!, 'https://example.test');
  expect(src.searchParams.get('image')).toBe('poster');
  expect(src.searchParams.get('path')).toBe('trip/Part #1.mkv');
  expect(src.searchParams.get('version')).toBe('v1');
});

it('checks the current version when a tile becomes visible again, and drops thumbnails on access denial', async () => {
  const registry = new VisibleThumbnails();
  const view = render(<FileThumbnail registry={registry} {...photo} />);
  vi.mocked(apiFetch).mockResolvedValueOnce(response({ 'trip/Portrait.jpg': 'p1' }));
  await act(async () => visible(true));
  await act(async () => { visible(false); changed(4); });
  expect(apiFetch).toHaveBeenCalledOnce();
  expect(view.queryByAltText(photo.name)).toBeNull();
  vi.mocked(apiFetch).mockResolvedValueOnce(response({ 'trip/Portrait.jpg': 'p2' }));
  await act(async () => visible(true));
  expect(view.getByAltText(photo.name).getAttribute('src')).toContain('version=p2');
  vi.mocked(apiFetch).mockResolvedValueOnce(new Response(null, { status: 403 }));
  await act(async () => changed(4));
  expect(view.queryByAltText(photo.name)).toBeNull();
});

it('discards an obsolete in-flight snapshot and aborts outstanding reads on unmount', async () => {
  const registry = new VisibleThumbnails();
  let release!: (value: Response) => void;
  vi.mocked(apiFetch).mockImplementationOnce(() => new Promise(resolve => { release = resolve; }))
    .mockResolvedValueOnce(response({ 'trip/Portrait.jpg': 'latest' }));
  const view = render(<FileThumbnail registry={registry} {...photo} />);
  await act(async () => visible(true));
  await act(async () => { changed(4); changed(4); });
  expect(apiFetch).toHaveBeenCalledOnce();
  await act(async () => release(response({})));
  expect(view.getByAltText(photo.name).getAttribute('src')).toContain('version=latest');
  let finish!: (value: Response) => void;
  vi.mocked(apiFetch).mockImplementationOnce(() => new Promise(resolve => { finish = resolve; }));
  await act(async () => changed(4));
  const signal = vi.mocked(apiFetch).mock.calls.at(-1)?.[1]?.signal;
  view.unmount();
  expect(signal?.aborted).toBe(true);
  await act(async () => finish(response({})));
});
