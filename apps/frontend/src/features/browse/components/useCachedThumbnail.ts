import { useEffect, useRef, useState } from 'react';
import type { VisibleThumbnails } from './visibleThumbnails';

export interface ThumbnailSource {
  registry: VisibleThumbnails;
  spaceId: number;
  path: string;
  modified: string;
  size: number;
  image: 'thumb' | 'poster' | 'cover';
}

export function useCachedThumbnail({ registry, spaceId, path, modified, size, image }: ThumbnailSource) {
  const container = useRef<HTMLDivElement>(null);
  const relative = path.replace(/^\/+/, '');
  const params = new URLSearchParams({ image: image === 'poster' ? 'poster' : 'thumb', path: relative });
  if (modified) {
    params.set('modified', modified);
    params.set('size', String(size));
  }
  const request = `/api/spaces/${spaceId}/preview?${params}`;
  const [preview, setPreview] = useState<{ request: string; version: string }>();
  useEffect(() => {
    const node = container.current;
    if (!node) return;
    return registry.watch(node, spaceId, relative, version => {
      setPreview(previous => {
        if (!version) return undefined;
        if (previous?.request === request && previous.version === version) return previous;
        return { request, version };
      });
    });
  }, [registry, request, spaceId, relative]);

  const src = preview?.request === request ? `${request}&version=${encodeURIComponent(preview.version)}` : undefined;
  return { container, src, onError: () => setPreview(undefined) };
}
