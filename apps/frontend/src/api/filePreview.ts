import { apiFetch } from './client';

const imageTypes = new Set(['image/png', 'image/jpeg', 'image/gif', 'image/webp']);
const mib = 1024 * 1024;

export type FilePreviewResult =
  | { kind: 'image'; blob: Blob }
  | { kind: 'pdf'; bytes: ArrayBuffer }
  | { kind: 'text'; text: string }
  | { kind: 'unsupported' | 'tooLarge' | 'forbidden' | 'missing' | 'error' };

export async function fetchFilePreview(spaceId: number, path: string, signal: AbortSignal): Promise<FilePreviewResult> {
  const response = await apiFetch(`/api/spaces/${spaceId}/preview?path=${encodeURIComponent(path)}`, {
    signal,
    cache: 'no-store',
    redirect: 'error',
  });

  if (response.status === 415) return { kind: 'unsupported' };
  if (response.status === 413) return { kind: 'tooLarge' };
  if (response.status === 401 || response.status === 403) return { kind: 'forbidden' };
  if (response.status === 404) return { kind: 'missing' };
  if (!response.ok) return { kind: 'error' };

  const kind = response.headers.get('X-Cohesion-Preview-Kind');
  const type = response.headers.get('Content-Type')?.split(';', 1)[0].trim().toLowerCase() ?? '';
  const limit = (kind === 'text' ? 1 : 20) * mib;
  if (Number(response.headers.get('Content-Length')) > limit) return { kind: 'tooLarge' };

  if (kind === 'image' && imageTypes.has(type)) {
    const blob = await response.blob();
    return blob.size > limit ? { kind: 'tooLarge' } : { kind, blob };
  }
  if ((kind === 'text' && type === 'text/plain') || (kind === 'pdf' && type === 'application/pdf')) {
    const bytes = await response.arrayBuffer();
    if (bytes.byteLength > limit) return { kind: 'tooLarge' };
    return kind === 'text' ? { kind, text: new TextDecoder().decode(bytes) } : { kind, bytes };
  }
  return { kind: 'error' };
}
