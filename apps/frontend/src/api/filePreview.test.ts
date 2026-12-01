import { describe, expect, it, vi } from 'vitest';
import { apiFetch } from './client';
import { fetchFilePreview } from './filePreview';

vi.mock('./client', () => ({ apiFetch: vi.fn() }));

const signal = new AbortController().signal;

describe('fetchFilePreview', () => {
  it('loads an encoded path and treats text as a UTF-8 string', async () => {
    const content = '<script>한글</script>';
    vi.mocked(apiFetch).mockResolvedValueOnce(new Response(content, {
      headers: { 'X-Cohesion-Preview-Kind': 'text', 'Content-Type': 'text/plain; charset=utf-8' },
    }));

    await expect(fetchFilePreview(2, '문서/a# & b.txt', signal)).resolves.toEqual({ kind: 'text', text: content });
    expect(apiFetch).toHaveBeenCalledWith('/api/spaces/2/preview?path=%EB%AC%B8%EC%84%9C%2Fa%23%20%26%20b.txt', {
      signal, cache: 'no-store', redirect: 'error',
    });
  });

  it.each([
    [401, 'forbidden'], [403, 'forbidden'], [404, 'missing'], [413, 'tooLarge'], [415, 'unsupported'], [500, 'error'],
  ])('classifies a %i response as %s', async (status: number, kind: string) => {
    vi.mocked(apiFetch).mockResolvedValueOnce(new Response(null, { status }));
    await expect(fetchFilePreview(2, 'file', signal)).resolves.toEqual({ kind });
  });

  it.each([
    ['image', 'image/svg+xml'], ['text', 'text/html'], ['pdf', 'text/html'], ['', 'image/png'],
  ])('rejects the kind %s and type %s combination', async (kind: string, type: string) => {
    vi.mocked(apiFetch).mockResolvedValueOnce(new Response('<svg/>', {
      headers: { 'X-Cohesion-Preview-Kind': kind, 'Content-Type': type },
    }));
    await expect(fetchFilePreview(2, 'file', signal)).resolves.toEqual({ kind: 'error' });
  });

  it('limits text bytes even without a declared content length', async () => {
    vi.mocked(apiFetch).mockResolvedValueOnce(new Response(new Uint8Array(1024 * 1024 + 1), {
      headers: { 'X-Cohesion-Preview-Kind': 'text', 'Content-Type': 'text/plain' },
    }));
    await expect(fetchFilePreview(2, 'file', signal)).resolves.toEqual({ kind: 'tooLarge' });
  });
});
