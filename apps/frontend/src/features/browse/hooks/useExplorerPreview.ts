import { useCallback, useEffectEvent, useLayoutEffect, useMemo, useRef } from 'react';
import type { RefObject } from 'react';
import { useLocation, useNavigate } from 'react-router';
import type { FileNode } from '../types';

interface ReturnPosition {
  scope: string;
  path: string;
  top: number;
  left: number;
}

interface PreviewTarget {
  origin: ReturnPosition;
  scope: string;
  path: string;
}

export function useExplorerPreview(
  scope: string | null,
  sortedContent: FileNode[],
  viewportRef: RefObject<HTMLDivElement | null>,
  reveal?: (path: string) => void,
) {
  const revealOpener = useEffectEvent((path: string) => reveal?.(path));
  const files = useMemo(() => sortedContent.filter((item) => !item.isDir), [sortedContent]);
  const location = useLocation();
  const navigate = useNavigate();
  const target: PreviewTarget | undefined = location.state?.viewer;
  const address = location.pathname + location.search + location.hash;
  const restore = useRef<ReturnPosition | null>(null);
  const openingPath = useRef<string | null>(null);
  const index = target?.scope === scope ? files.findIndex((item) => item.path === target.path) : -1;
  const file = files[index];
  const isOpen = index >= 0;

  useLayoutEffect(() => {
    openingPath.current = null;
    if (isOpen && target) {
      restore.current = target.origin;
      return;
    }
    if (!restore.current) return;

    const saved = restore.current;
    restore.current = null;
    if (target) {
      const state = { ...location.state };
      delete state.viewer;
      void navigate(address, { replace: true, state });
    }
    const viewport = viewportRef.current;
    if (!viewport || saved.scope !== scope) return;

    const opener = Array.from(viewport.querySelectorAll<HTMLElement>('[data-explorer-item]'))
      .find((item) => item.dataset.explorerItem === saved.path);
    (opener ?? viewport).focus({ preventScroll: true });
    viewport.scrollTop = saved.top;
    viewport.scrollLeft = saved.left;
    if (!opener) revealOpener(saved.path);
  }, [isOpen, scope, viewportRef, target, location.state, navigate, address]);

  const open = useCallback((path: string) => {
    if (scope === null || !files.some((item) => item.path === path)) return;
    // Repeated taps can arrive before the first viewer history entry mounts.
    if (openingPath.current === path || (isOpen && target?.path === path)) return;
    openingPath.current = path;

    const viewport = viewportRef.current;
    const origin = isOpen && target ? target.origin : {
      scope, path, top: viewport?.scrollTop ?? 0, left: viewport?.scrollLeft ?? 0,
    };
    void navigate(address, {
      replace: isOpen,
      state: { ...location.state, viewer: { scope, path, origin } },
    });
  }, [address, files, isOpen, location.state, navigate, scope, target, viewportRef]);

  const close = useCallback(() => { void navigate(-1); }, [navigate]);

  return {
    file,
    previous: isOpen ? files[index - 1] : undefined,
    next: isOpen ? files[index + 1] : undefined,
    open,
    close,
  };
}
