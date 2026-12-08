import { FileTypeIcon } from './FileTypeIcon';
import { useCachedThumbnail, type ThumbnailSource } from './useCachedThumbnail';

export function FileThumbnail({ name, compact = false, ...source }: ThumbnailSource & { name: string; compact?: boolean }) {
  const { container, src, onError } = useCachedThumbnail(source);
  return <div ref={container} style={{
    height: compact ? 'var(--compact-preview-height, 44px)' : 128, width: compact ? 'var(--compact-preview-width, 40px)' : undefined, display: 'grid', placeItems: 'center', position: 'relative', overflow: 'hidden',
    borderRadius: compact ? 3 : 6, backgroundColor: compact ? undefined : 'var(--ant-color-fill-tertiary, rgba(119, 141, 169, 0.12))',
  }}>
    {!src && <FileTypeIcon filename={name} size={compact ? 24 : 48} />}
    {src && <img key={src} src={src} alt={name} onError={onError}
      style={{ position: 'absolute', inset: 0, width: '100%', height: '100%', objectFit: source.image === 'cover' ? 'contain' : 'cover' }} />}
  </div>;
}
