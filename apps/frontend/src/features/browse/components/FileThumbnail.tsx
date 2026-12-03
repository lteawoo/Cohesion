import { useEffect, useRef, useState } from 'react';
import { FileTypeIcon } from './FileTypeIcon';
import type { VisibleThumbnails } from './visibleThumbnails';

interface FileThumbnailProps {
  registry: VisibleThumbnails;
  spaceId: number;
  path: string;
  name: string;
  modified: string;
  size: number;
  image: 'thumb' | 'poster';
}

export function FileThumbnail({ registry, spaceId, path, name, modified, size, image }: FileThumbnailProps) {
  const container = useRef<HTMLDivElement>(null);
  const relative = path.replace(/^\/+/, '');
  const params = new URLSearchParams({ image, path: relative, modified, size: String(size) });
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
  return <div ref={container} style={{
    height: 128, display: 'grid', placeItems: 'center', position: 'relative', overflow: 'hidden',
    borderRadius: 6, backgroundColor: 'var(--ant-color-fill-tertiary, rgba(119, 141, 169, 0.12))',
  }}>
    <FileTypeIcon filename={name} size={48} />
    {src && <img key={src} src={src} alt={name} onError={() => setPreview(undefined)}
      style={{ position: 'absolute', inset: 0, width: '100%', height: '100%', objectFit: 'cover' }} />}
  </div>;
}
