import type { StorageKind } from './api';

export function storagePathName(segment: string, kind?: StorageKind | false): string {
  if (kind !== 'google_drive' || !segment.includes('~')) return segment;
  const encoded = segment.slice(segment.indexOf('~') + 1).replace(/-/g, '+').replace(/_/g, '/');
  try {
    return new TextDecoder().decode(Uint8Array.from(atob(encoded), character => character.charCodeAt(0)));
  } catch {
    return segment;
  }
}
