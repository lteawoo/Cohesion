import { getPlaybackInfo, PlaybackRequestError, type PlaybackInfo } from './playback';
import { apiFetch } from './client';

const imageTypes = new Set(['image/png', 'image/jpeg', 'image/gif', 'image/webp']);
const mib = 1024 * 1024;

type PreviewFailure = { kind: 'unsupported' | 'tooLarge' | 'forbidden' | 'missing' | 'error' };

export type MediaFilePreview = ({ kind: 'audio' } | { kind: 'video' }) & { url: string; profile?: PlaybackInfo };
export type MediaPreviewFailure = PreviewFailure | { kind: 'mediaError' };

export type FilePreviewResult =
  | { kind: 'image'; blob: Blob }
  | { kind: 'pdf'; bytes: ArrayBuffer }
  | { kind: 'text'; text: string }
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

export async function fetchFilePreview(spaceId: number, path: string, signal: AbortSignal): Promise<FilePreviewResult> {
  const url = `/api/spaces/${spaceId}/preview?path=${encodeURIComponent(path)}`;
  const metadata = await requestPreview(url, 'HEAD', signal);
  if (!metadata.ok) {
    if ([413, 415].includes(metadata.status) && /\.(mp4|mov|m4v|mkv|webm|avi|ts|flac|m4a|aac|ogg|opus|wav|mp3)$/i.test(path)) {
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
  if (kind === 'video' && mime === 'video/mp4') return { kind, url };
  if (kind !== 'image' && kind !== 'text' && kind !== 'pdf') return { kind: 'error' };

  signal.throwIfAborted();
  const response = await requestPreview(url, 'GET', signal);
  if (!response.ok) return previewFailure(response.status);

  const actual = previewType(response);
  if (actual.kind !== kind) {
    // The file may have been replaced after HEAD. Stop reading the unexpected response.
    await response.body?.cancel();
    return { kind: 'error' };
  }

  const limit = (kind === 'text' ? 1 : 20) * mib;
  if (Number(response.headers.get('Content-Length')) > limit) {
    await response.body?.cancel();
    return { kind: 'tooLarge' };
  }

  if (kind === 'image' && actual.mime && imageTypes.has(actual.mime)) {
    const blob = await response.blob();
    return blob.size > limit ? { kind: 'tooLarge' } : { kind, blob };
  }
  if ((kind === 'text' && actual.mime === 'text/plain') || (kind === 'pdf' && actual.mime === 'application/pdf')) {
    const bytes = await response.arrayBuffer();
    if (bytes.byteLength > limit) return { kind: 'tooLarge' };
    return kind === 'text' ? { kind, text: new TextDecoder().decode(bytes) } : { kind, bytes };
  }
  await response.body?.cancel();
  return { kind: 'error' };
}
