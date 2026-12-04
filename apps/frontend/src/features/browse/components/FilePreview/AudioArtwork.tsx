import { useState } from 'react';
import { MdMusicNote } from 'react-icons/md';
import type { FileNode } from '../../types';
import { useCachedThumbnail } from '../useCachedThumbnail';
import { VisibleThumbnails } from '../visibleThumbnails';

export default function AudioArtwork({ file, spaceId }: { file: FileNode; spaceId: number }) {
  const [registry] = useState(() => new VisibleThumbnails());
  const { container, src, onError } = useCachedThumbnail({
    registry, spaceId, path: file.path, modified: file.modTime, size: file.size, image: 'cover',
  });

  return <div className="audio-artwork" ref={container} aria-hidden="true">
    {src ? <img key={src} src={src} alt="" onError={onError} /> : <MdMusicNote />}
  </div>;
}
