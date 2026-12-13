import { getPlaybackInfo, PlaybackRequestError, type PlaybackInfo } from './playback';
import { getFileCategory, getFileExtension } from '@/features/browse/utils/fileTypeUtils';
import { apiFetch } from './client';

const imageTypes = new Set(['image/png', 'image/jpeg', 'image/gif', 'image/webp']);
const mib = 1024 * 1024;

type PreviewFailure = { kind: 'unsupported' | 'tooLarge' | 'forbidden' | 'missing' | 'error' };

export type MediaFilePreview = ({ kind: 'audio' } | { kind: 'video'; revision?: string }) & { url: string; profile?: PlaybackInfo };
export type MediaPreviewFailure = PreviewFailure | { kind: 'mediaError' };

export interface ComicPreview {
  kind: 'comic';
  url: string;
  pageCount: number;
}

export type FilePreviewResult =
  | ComicPreview
  | { kind: 'image'; blob: Blob }
  | { kind: 'pdf'; url: string }
  | { kind: 'text'; text: string; next?: string }
  | MediaFilePreview
  | { kind: 'mediaError' | 'toolsUnavailable' }
  | PreviewFailure;

function requestPreview(url: string, method: 'HEAD' | 'GET', signal: AbortSignal) {
  return apiFetch(url, { method, signal, cache: 'no-store', redirect: 'error' });
}

function previewFailure(status: number): PreviewFailure {
  if (status === 415) return { kind: 'unsupported' };
  if (status === 413) return { kind: 'tooLarge' };
  if (status === 401 || status === 403) return { kind: 'forbidden' };
  if (status === 404) return { kind: 'missing' };
  return { kind: 'error' };
}

function previewType(response: Response) {
  return {
    kind: response.headers.get('X-Cohesion-Preview-Kind'),
    mime: response.headers.get('Content-Type')?.split(';', 1)[0].trim().toLowerCase(),
  };
}

export async function checkMediaPreview(
  url: string,
  signal: AbortSignal,
  onUnauthorized: () => void,
): Promise<MediaPreviewFailure | { kind: 'ready' }> {
  // Native media errors do not expose the failed HTTP status.
  const response = await apiFetch(url, { method: 'HEAD', signal, cache: 'no-store', redirect: 'error' }, { onUnauthorized });
  if (response.ok) return { kind: 'ready' };
  if (response.status === 415 || response.status === 413) return { kind: 'mediaError' };
  return previewFailure(response.status);
}

async function readTextPage(response: Response, url: string): Promise<Extract<FilePreviewResult, {kind: 'text'}> | PreviewFailure> {
  if (!response.ok) return previewFailure(response.status);
  const { kind, mime } = previewType(response);
  if (kind !== 'text' || mime !== 'text/plain') {
    await response.body?.cancel();
    return { kind: 'error' };
  }
  if (Number(response.headers.get('Content-Length')) > mib) {
    await response.body?.cancel();
    return { kind: 'tooLarge' };
  }
  const bytes = await response.arrayBuffer();
  if (bytes.byteLength > mib) return { kind: 'tooLarge' };
  const text = new TextDecoder('utf-8', { fatal: true, ignoreBOM: url.includes('&offset=') }).decode(bytes);
  const offset = response.headers.get('X-Cohesion-Next-Offset');
  if (!offset) return { kind: 'text', text };
  const revision = response.headers.get('X-Cohesion-Revision');
  if (!revision || !/^\d+$/.test(offset)) return { kind: 'error' };
  const base = url.split('&offset=')[0];
  return { kind: 'text', text, next: base + '&offset=' + offset + '&revision=' + encodeURIComponent(revision) };
}

export async function fetchTextPage(url: string, signal: AbortSignal) {
  return readTextPage(await requestPreview(url, 'GET', signal), url);
}

export async function fetchFilePreview(spaceId: number, path: string, signal: AbortSignal): Promise<FilePreviewResult> {
  const url = `/api/spaces/${spaceId}/preview?path=${encodeURIComponent(path)}`;
  if (getFileExtension(path) === 'cbz') {
    const manifestUrl = url + '&format=comic';
    const response = await requestPreview(manifestUrl, 'GET', signal);
    if (!response.ok) return previewFailure(response.status);
    const { pageCount, revision } = await response.json();
    if (!Number.isSafeInteger(pageCount) || pageCount < 0 || typeof revision !== 'string' || !revision) {
      return { kind: 'error' };
    }
    return { kind: 'comic', pageCount, url: manifestUrl + '&revision=' + encodeURIComponent(revision) };
  }
  const metadata = await requestPreview(url, 'HEAD', signal);
  if (!metadata.ok) {
    const category = getFileCategory(path);
    if ([413, 415].includes(metadata.status) && (category === 'audio' || category === 'video' || getFileExtension(path) === 'ts')) {
      try {
        const profile = await getPlaybackInfo(url, signal);
        return { kind: profile.kind, url, profile };
      } catch (error) {
        if (!(error instanceof PlaybackRequestError)) throw error;
        if (error.status === 503) return { kind: 'toolsUnavailable' };
        return previewFailure(error.status);
      }
    }
    return previewFailure(metadata.status);
  }

  const { kind, mime } = previewType(metadata);
  if (kind === 'audio' && (mime === 'audio/mpeg' || mime === 'audio/wav')) return { kind, url };
  if (kind === 'video' && mime === 'video/mp4') {
    return { kind, url, revision: metadata.headers.get('X-Cohesion-Revision') ?? undefined };
  }
  signal.throwIfAborted();
  if (kind === 'pdf' && mime === 'application/pdf') {
    const revision = metadata.headers.get('X-Cohesion-Revision');
    return { kind, url: url + '&format=pdf' + (revision ? '&revision=' + encodeURIComponent(revision) : '') };
  }
  if (kind === 'text' && mime === 'text/plain') return fetchTextPage(url, signal);
  if (kind !== 'image' || !mime || !imageTypes.has(mime)) return { kind: 'error' };
  const response = await requestPreview(url + '&image=screen', 'GET', signal);
  if (!response.ok) return previewFailure(response.status);

  const actual = previewType(response);
  if (actual.kind !== kind) {
    // The file may have been replaced after HEAD. Stop reading the unexpected response.
    await response.body?.cancel();
    return { kind: 'error' };
  }

  const limit = 20 * mib;
  if (Number(response.headers.get('Content-Length')) > limit) {
    await response.body?.cancel();
    return { kind: 'tooLarge' };
  }

  if (actual.mime && imageTypes.has(actual.mime)) {
    const blob = await response.blob();
    return blob.size > limit ? { kind: 'tooLarge' } : { kind, blob };
  }
  await response.body?.cancel();
  return { kind: 'error' };
}

export async function fetchComicPage(url: string, signal: AbortSignal) {
  const response = await requestPreview(url, 'GET', signal);
  if (response.status === 409) return { kind: 'comicChanged' } as const;
  if (!response.ok) return previewFailure(response.status);
  const { mime } = previewType(response);
  if (!mime || !imageTypes.has(mime)) {
    await response.body?.cancel();
    return { kind: 'error' } as const;
  }
  return { kind: 'image', blob: await response.blob() } as const;
}
