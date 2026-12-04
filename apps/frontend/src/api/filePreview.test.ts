import { beforeEach, describe, expect, it, vi } from 'vitest';
import { apiFetch } from './client';
import { checkMediaPreview, fetchComicPage, fetchFilePreview } from './filePreview';

vi.mock('./client', () => ({ apiFetch: vi.fn() }));

const signal = new AbortController().signal;
const path = '문서/a# & b.txt';
const url = '/api/spaces/2/preview?path=%EB%AC%B8%EC%84%9C%2Fa%23%20%26%20b.txt';

function previewResponse(kind: string, mime: string, body: BodyInit | null = null) {
  return new Response(body, { headers: { 'X-Cohesion-Preview-Kind': kind, 'Content-Type': mime } });
}

describe('fetchFilePreview', () => {
  beforeEach(() => vi.clearAllMocks());

  it('loads an encoded path and treats text as a UTF-8 string', async () => {
    const content = '<script>한글</script>';
    vi.mocked(apiFetch)
      .mockResolvedValueOnce(previewResponse('text', 'text/plain; charset=utf-8'))
      .mockResolvedValueOnce(previewResponse('text', 'text/plain; charset=utf-8', content));

    await expect(fetchFilePreview(2, path, signal)).resolves.toEqual({ kind: 'text', text: content });
    expect(apiFetch).toHaveBeenNthCalledWith(1, url, {
      method: 'HEAD', signal, cache: 'no-store', redirect: 'error',
    });
    expect(apiFetch).toHaveBeenNthCalledWith(2, url, {
      method: 'GET', signal, cache: 'no-store', redirect: 'error',
    });
  });

  it('opens a comic through its manifest and loads only the selected revision-bound page', async () => {
    const path = '만화/a #1.CBZ';
    const manifest = '/api/spaces/2/preview?path=' + encodeURIComponent(path) + '&format=comic';
    vi.mocked(apiFetch).mockResolvedValueOnce(Response.json({ pageCount: 3, revision: 'r/&' }));
    const preview = await fetchFilePreview(2, path, signal);
    expect(preview).toEqual({ kind: 'comic', pageCount: 3, url: manifest + '&revision=r%2F%26' });
    expect(apiFetch).toHaveBeenCalledTimes(1);
    expect(apiFetch).toHaveBeenCalledWith(manifest, expect.objectContaining({ signal, method: 'GET' }));
    if (preview.kind !== 'comic') throw new Error('expected comic');
    vi.mocked(apiFetch).mockResolvedValueOnce(previewResponse('comic', 'image/png', 'page'));
    expect((await fetchComicPage(preview.url + '&page=2', signal)).kind).toBe('image');
    expect(apiFetch).toHaveBeenLastCalledWith(manifest + '&revision=r%2F%26&page=2', expect.objectContaining({ signal }));
  });

  it('detects a comic replaced after opening rather than mixing pages from different revisions', async () => {
    vi.mocked(apiFetch).mockResolvedValueOnce(new Response(null, { status: 409 }));
    expect(await fetchComicPage('/page', signal)).toEqual({ kind: 'comicChanged' });
  });

  it('hands a revision-bound PDF URL to the range reader', async () => {
    const metadata = previewResponse('pdf', 'application/pdf');
    metadata.headers.set('X-Cohesion-Revision', 'abc-123');
    vi.mocked(apiFetch).mockResolvedValueOnce(metadata);
    await expect(fetchFilePreview(2, path, signal)).resolves.toEqual({kind: 'pdf', url: url + '&format=pdf&revision=abc-123'});
    expect(apiFetch).toHaveBeenCalledTimes(1);
  });

  it.each([['audio', 'audio/mpeg'], ['audio', 'audio/wav'], ['video', 'video/mp4']])(
    'hands %s %s to the browser without reading the response body', async (kind: string, mime: string) => {
      const metadata = previewResponse(kind, mime);
      metadata.headers.set('Content-Length', String(200 * 1024 * 1024));
      const blob = vi.spyOn(metadata, 'blob');
      const arrayBuffer = vi.spyOn(metadata, 'arrayBuffer');
      vi.mocked(apiFetch).mockResolvedValueOnce(metadata);

      await expect(fetchFilePreview(2, path, signal)).resolves.toEqual({ kind, url });
      expect(apiFetch).toHaveBeenCalledExactlyOnceWith(url, {
        method: 'HEAD', signal, cache: 'no-store', redirect: 'error',
      });
      expect(blob).not.toHaveBeenCalled();
      expect(arrayBuffer).not.toHaveBeenCalled();
    },
  );

  it.each([
    [401, 'forbidden'], [403, 'forbidden'], [404, 'missing'], [413, 'tooLarge'], [415, 'unsupported'], [500, 'error'],
  ])('classifies a %i response as %s', async (status: number, kind: string) => {
    vi.mocked(apiFetch).mockResolvedValueOnce(new Response(null, { status }));
    await expect(fetchFilePreview(2, 'file', signal)).resolves.toEqual({ kind });
  });

  it.each([
    ['image', 'image/svg+xml'], ['text', 'text/html'], ['pdf', 'text/html'], ['audio', 'text/html'], ['video', 'text/html'],
  ])('rejects the kind %s and type %s combination', async (kind: string, type: string) => {
    vi.mocked(apiFetch).mockResolvedValueOnce(previewResponse(kind, type));
    await expect(fetchFilePreview(2, 'file', signal)).resolves.toEqual({ kind: 'error' });
  });

  it('limits text bytes even without a declared content length', async () => {
    vi.mocked(apiFetch)
      .mockResolvedValueOnce(previewResponse('text', 'text/plain'))
      .mockResolvedValueOnce(previewResponse('text', 'text/plain', new Uint8Array(1024 * 1024 + 1)));
    await expect(fetchFilePreview(2, 'file', signal)).resolves.toEqual({ kind: 'tooLarge' });
  });

  it('cancels a GET response if the file was replaced with media after HEAD', async () => {
    const replacement = previewResponse('video', 'video/mp4', 'video content');
    const cancel = vi.spyOn(replacement.body!, 'cancel');
    vi.mocked(apiFetch)
      .mockResolvedValueOnce(previewResponse('text', 'text/plain'))
      .mockResolvedValueOnce(replacement);

    await expect(fetchFilePreview(2, path, signal)).resolves.toEqual({ kind: 'error' });
    expect(cancel).toHaveBeenCalledTimes(1);
  });

  it('does not start a GET after a canceled HEAD', async () => {
    const controller = new AbortController();
    vi.mocked(apiFetch).mockResolvedValueOnce(previewResponse('text', 'text/plain'));
    const preview = fetchFilePreview(2, path, controller.signal);
    controller.abort();

    await expect(preview).rejects.toHaveProperty('name', 'AbortError');
    expect(apiFetch).toHaveBeenCalledTimes(1);
  });
});

describe('checkMediaPreview', () => {
  it.each([[200, 'ready'], [415, 'mediaError'], [403, 'forbidden'], [404, 'missing']])(
    'maps status %i to %s after a native player error', async (status: number, kind: string) => {
      vi.mocked(apiFetch).mockResolvedValueOnce(new Response(null, { status }));
      const onUnauthorized = vi.fn();
      await expect(checkMediaPreview(url, signal, onUnauthorized)).resolves.toEqual({ kind });
      expect(apiFetch).toHaveBeenLastCalledWith(url, {
        method: 'HEAD', signal, cache: 'no-store', redirect: 'error',
      }, { onUnauthorized });
    },
  );
});
