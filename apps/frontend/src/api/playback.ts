import { apiFetch } from './client';

export interface PlaybackInfo {
  kind: 'audio' | 'video';
  duration: number;
  originalMime: string;
  edge: number;
  qualities: number[];
  revision: string;
}

export class PlaybackRequestError extends Error {
  readonly status: number;
  constructor(status: number) {
    super('Media information unavailable');
    this.status = status;
  }
}

export async function getPlaybackInfo(url: string, signal: AbortSignal): Promise<PlaybackInfo> {
  const response = await apiFetch(url + '&stream=info', { signal, cache: 'no-store', redirect: 'error' });
  if (!response.ok) throw new PlaybackRequestError(response.status);
  return response.json();
}

export function playbackUrl(url: string, info: PlaybackInfo, quality: 'original' | number) {
  const params = new URLSearchParams({
    revision: info.revision,
    stream: quality === 'original' ? 'original' : 'playlist',
  });
  if (typeof quality === 'number') params.set('quality', String(quality));
  return url + '&' + params;
}
