import { FileTypeIcon } from './FileTypeIcon';
import { useCachedThumbnail, type ThumbnailSource } from './useCachedThumbnail';

export function FileThumbnail({ name, ...source }: ThumbnailSource & { name: string }) {
  const { container, src, onError } = useCachedThumbnail(source);
  return <div ref={container} style={{
    height: 128, display: 'grid', placeItems: 'center', position: 'relative', overflow: 'hidden',
    borderRadius: 6, backgroundColor: 'var(--ant-color-fill-tertiary, rgba(119, 141, 169, 0.12))',
  }}>
    {!src && <FileTypeIcon filename={name} size={48} />}
    {src && <img key={src} src={src} alt={name} onError={onError}
      style={{ position: 'absolute', inset: 0, width: '100%', height: '100%', objectFit: source.image === 'cover' ? 'contain' : 'cover' }} />}
  </div>;
}
