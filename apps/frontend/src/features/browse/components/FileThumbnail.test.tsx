import { act, render } from '@testing-library/react';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { apiFetch } from '@/api/client';
import AudioArtwork from './FilePreview/AudioArtwork';
import { getThumbnailKind } from '../utils/fileTypeUtils';
import { FileThumbnail } from './FileThumbnail';
import { VisibleThumbnails } from './visibleThumbnails';

vi.mock('@/api/client', () => ({ apiFetch: vi.fn() }));

let nodes: Element[];
let notify: (entries: { target: Element; isIntersecting: boolean; intersectionRatio?: number }[]) => void;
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

it('prioritizes fully visible tiles and cancels only when the entire batch leaves', async () => {
  const registry = new VisibleThumbnails();
  const updates = [vi.fn(), vi.fn(), vi.fn()];
  const stops = updates.map((update, i) => registry.watch(document.createElement('div'), i === 2 ? 5 : 4, String(i), update));
  let release!: (result: Response) => void;
  let finish!: (result: Response) => void;
  vi.mocked(apiFetch).mockImplementationOnce(() => new Promise(resolve => { release = resolve; }))
    .mockImplementationOnce(() => new Promise(resolve => { finish = resolve; }));
  const show = (i: number, ratio: number) => notify([{ target: nodes[i], isIntersecting: ratio > 0, intersectionRatio: ratio }]);
  await act(async () => { show(2, 0.1); show(0, 0.5); show(1, 1); });
  const first = vi.mocked(apiFetch).mock.calls[0][1];
  expect(JSON.parse(String(first?.body)).paths).toEqual(['1', '0']);
  await act(async () => show(0, 0));
  expect(first?.signal?.aborted).toBe(false);
  await act(async () => show(1, 0));
  expect(first?.signal?.aborted).toBe(true);
  expect(apiFetch).toHaveBeenCalledTimes(2);
  await act(async () => release(response({ '0': 'stale' })));
  expect(updates[0]).not.toHaveBeenCalledWith('stale');
  await act(async () => finish(response({ '2': 'new' })));
  expect(updates[2]).toHaveBeenCalledWith('new');
  stops.forEach(stop => stop());
});

it('keeps the replacement request active after a cancelled response finishes late', async () => {
  const registry = new VisibleThumbnails();
  let release!: (result: Response) => void;
  vi.mocked(apiFetch).mockImplementationOnce(() => new Promise(resolve => { release = resolve; }))
    .mockImplementationOnce(() => new Promise(() => {}));
  const first = registry.watch(document.createElement('div'), 4, 'a', vi.fn());
  const second = registry.watch(document.createElement('div'), 5, 'b', vi.fn());
  await act(async () => visible(true));
  await act(async () => first());
  expect(apiFetch).toHaveBeenCalledTimes(2);
  await act(async () => release(response({})));
  await act(async () => changed(5));
  expect(apiFetch).toHaveBeenCalledTimes(2);
  second();
  expect(vi.mocked(apiFetch).mock.calls[1][1]?.signal?.aborted).toBe(true);
});

it('displays complete portrait covers from cached previews', async () => {
  const registry = new VisibleThumbnails();
  const book = { ...photo, image: 'cover' as const, name: 'Guide.PDF', path: '/Guide.PDF' };
  const view = render(<FileThumbnail registry={registry} {...book} />);
  vi.mocked(apiFetch).mockResolvedValueOnce(response({ 'Guide.PDF': 'v1' }));
  await act(async () => visible(true));
  const img = view.getByAltText(book.name) as HTMLImageElement;
  expect(img.style.objectFit).toBe('contain');
  expect(img.src).toContain('image=thumb');
});

it('keeps audio playable without artwork and reuses a ready cover after the worker reports a change', async () => {
  const file = { path: '/album/Track.m4a', name: 'Track.m4a', modTime: photo.modified, size: 500, isDir: false };
  const view = render(<AudioArtwork file={file} spaceId={4} />);
  vi.mocked(apiFetch).mockResolvedValueOnce(response({}));
  await act(async () => visible(true));
  expect(view.container.querySelector('img')).toBeNull();
  expect(view.container.querySelector('svg')).toBeTruthy();

  vi.mocked(apiFetch).mockResolvedValueOnce(response({ 'album/Track.m4a': 'art-v2' }));
  await act(async () => changed(4));
  const cover = view.container.querySelector('img')!;
  const url = new URL(cover.src);
  expect(url.pathname).toBe('/api/spaces/4/preview');
  expect(Object.fromEntries(url.searchParams)).toEqual({
    image: 'thumb', path: 'album/Track.m4a', modified: photo.modified, size: '500', version: 'art-v2',
  });
  expect(apiFetch).toHaveBeenCalledTimes(2);
  await act(async () => { cover.dispatchEvent(new Event('error')); });
  expect(view.container.querySelector('svg')).toBeTruthy();
  expect(view.container.querySelector('img')).toBeNull();
});

it('uses the poster, photo and cover endpoints only for worker-supported extensions', () => {
  for (const ext of ['pdf','docx','xlsx','pptx','odt','ods','odp','ora','kra','epub','cbz','mp3','aac','flac','m4a','m4b','ogg','oga','opus','wav']) {
    expect(getThumbnailKind('FILE.' + ext.toUpperCase())).toBe('cover');
  }
  for (const ext of ['jpeg','gif','webp','bmp','tif','tiff']) expect(getThumbnailKind('file.' + ext)).toBe('thumb');
  expect(getThumbnailKind('file.MKV')).toBe('poster');
  for (const ext of ['doc','xls','ppt','zip','svg','txt']) expect(getThumbnailKind('file.' + ext)).toBeUndefined();
});
