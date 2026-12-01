import { useCallback, useLayoutEffect, useMemo, useRef, useState } from 'react';
import type { RefObject } from 'react';
import type { FileNode } from '../types';

interface PreviewTarget {
  scope: string;
  path: string;
}

export function useFolderPreview(
  spaceId: number | undefined,
  folder: string,
  sortedContent: FileNode[],
  viewportRef: RefObject<HTMLDivElement | null>,
) {
  const scope = spaceId === undefined ? null : JSON.stringify([spaceId, folder]);
  const files = useMemo(() => sortedContent.filter((item) => !item.isDir), [sortedContent]);
  const [target, setTarget] = useState<PreviewTarget | null>(null);
  const restore = useRef<(PreviewTarget & { top: number; left: number }) | null>(null);
  const index = target?.scope === scope ? files.findIndex((item) => item.path === target.path) : -1;
  const file = files[index];
  const isOpen = index >= 0;

  if (target && !isOpen) setTarget(null);

  useLayoutEffect(() => {
    if (isOpen || !restore.current) return;

    const saved = restore.current;
    restore.current = null;
    const viewport = viewportRef.current;
    if (!viewport || saved.scope !== scope) return;

    const opener = Array.from(viewport.querySelectorAll<HTMLElement>('[data-explorer-item]'))
      .find((item) => item.dataset.explorerItem === saved.path);
    (opener ?? viewport).focus({ preventScroll: true });
    viewport.scrollTop = saved.top;
    viewport.scrollLeft = saved.left;
  }, [isOpen, scope, viewportRef]);

  const open = useCallback((path: string) => {
    if (scope === null || !files.some((item) => item.path === path)) return;

    const viewport = viewportRef.current;
    if (!isOpen && viewport) {
      restore.current = { scope, path, top: viewport.scrollTop, left: viewport.scrollLeft };
    }
    setTarget({ scope, path });
  }, [files, isOpen, scope, viewportRef]);

  const close = useCallback(() => setTarget(null), []);

  return {
    file,
    previous: isOpen ? files[index - 1] : undefined,
    next: isOpen ? files[index + 1] : undefined,
    open,
    close,
  };
}
