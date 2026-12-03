import { useEffect, useRef, useState } from 'react';
import { apiFetch } from '@/api/client';
import { FileTypeIcon } from './FileTypeIcon';

interface VideoThumbnailProps {
  spaceId: number;
  path: string;
  name: string;
  modified: string;
  size: number;
}

export function VideoThumbnail({ spaceId, path, name, modified, size }: VideoThumbnailProps) {
  const container = useRef<HTMLDivElement>(null);
  const [poster, setPoster] = useState<{ request: string; src: string }>();
  const params = new URLSearchParams({ image: 'poster', path: path.replace(/^\/+/, ''), modified, size: String(size) });
  const request = `/api/spaces/${spaceId}/preview?${params}`;

  useEffect(() => {
    const node = container.current;
    if (!node) return;
    let visible = false;
    let stopped = false;
    let source = '';
    let permanentFailure = false;
    let retryDelay = 2_000;
    let timer: number | undefined;
    let pending: AbortController | undefined;

    function cancelPoll() {
      window.clearTimeout(timer);
      pending?.abort();
      pending = undefined;
    }

    async function load() {
      if (!visible || stopped || pending || source || permanentFailure) return;
      const controller = new AbortController();
      pending = controller;
      try {
        const response = await apiFetch(request, { signal: controller.signal, cache: 'no-store' });
        if (controller.signal.aborted) return;
        if (response.status === 200 && response.headers.get('Content-Type') === 'image/jpeg') {
          const blob = await response.blob();
          if (controller.signal.aborted) return;
          source = URL.createObjectURL(blob);
          setPoster({ request, src: source });
          return;
        }
        if (response.status !== 202 && response.status < 500) {
          permanentFailure = true;
          return;
        }
      } catch {
        if (controller.signal.aborted) return;
      } finally {
        if (pending === controller) pending = undefined;
      }
      if (visible && !stopped) {
        timer = window.setTimeout(load, retryDelay);
        retryDelay = Math.min(retryDelay * 2, 15_000);
      }
    }

    const retry = (event: Event) => {
      if ((event as CustomEvent<number>).detail !== spaceId) return;
      permanentFailure = false;
      retryDelay = 2_000;
      window.clearTimeout(timer);
      void load();
    };
    window.addEventListener('cohesion:library-retry', retry);
    const observer = typeof IntersectionObserver === 'function'
      ? new IntersectionObserver(([entry]) => {
          visible = entry.isIntersecting;
          if (visible) void load();
          else cancelPoll();
        })
      : undefined;
    if (observer) observer.observe(node);
    else {
      visible = true;
      void load();
    }
    return () => {
      stopped = true;
      cancelPoll();
      observer?.disconnect();
      window.removeEventListener('cohesion:library-retry', retry);
      if (source) URL.revokeObjectURL(source);
    };
  }, [request, spaceId]);

  return <div ref={container} style={{
    height: 128, display: 'grid', placeItems: 'center', overflow: 'hidden', borderRadius: 6,
    backgroundColor: 'var(--ant-color-fill-tertiary, rgba(119, 141, 169, 0.12))',
  }}>
    {poster?.request === request
      ? <img src={poster.src} alt={name} style={{ width: '100%', height: '100%', objectFit: 'cover' }} />
      : <FileTypeIcon filename={name} size={48} />}
  </div>;
}
