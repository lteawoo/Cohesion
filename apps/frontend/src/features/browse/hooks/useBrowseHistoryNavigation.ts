import { useCallback, useEffectEvent, useLayoutEffect, useRef, useState, type RefObject } from 'react';

interface Visit {
  path: string;
}

interface NavigationState {
  pendingIndex?: number;
  spaceId?: number;
  entries: Visit[];
  index: number;
}

interface UseBrowseHistoryNavigationParams {
  reveal?: (path: string) => void;
  viewportRef: RefObject<HTMLDivElement | null>;
  itemsRef: RefObject<Map<string, HTMLElement>>;
  isLoading: boolean;
  isSearchMode: boolean;
  selectedPath: string;
  selectedSpaceId?: number;
  incomingSearchQuery: string;
  onNavigate: (path: string) => void;
  onNavigateSearch: (query: string) => void;
}

interface UseBrowseHistoryNavigationResult {
  canGoBack: boolean;
  canGoForward: boolean;
  goBack: () => void;
  goForward: () => void;
}

export function useBrowseHistoryNavigation({
  reveal,
  viewportRef,
  itemsRef,
  isLoading,
  isSearchMode,
  selectedPath,
  selectedSpaceId,
  incomingSearchQuery,
  onNavigate,
  onNavigateSearch,
}: UseBrowseHistoryNavigationParams): UseBrowseHistoryNavigationResult {
  const [navigationState, setNavigationState] = useState<NavigationState>({ entries: [], index: -1 });
  const positions = useRef(new WeakMap<Visit, number>());
  const revealOpener = useEffectEvent((path: string) => reveal?.(path));
  const spaceId = isSearchMode ? undefined : selectedSpaceId;

  const visit = navigationState.entries[navigationState.index];
  const nextVisit = navigationState.entries[navigationState.index + 1];
  if (navigationState.spaceId !== spaceId) {
    setNavigationState(spaceId === undefined
      ? { entries: [], index: -1 }
      : { spaceId, entries: [{ path: selectedPath }], index: 0 });
  } else if (visit && visit.path !== selectedPath) {
    const { entries, index, pendingIndex } = navigationState;
    if (pendingIndex !== undefined && entries[pendingIndex].path === selectedPath) {
      setNavigationState({ spaceId, entries, index: pendingIndex });
    } else {
      setNavigationState({ spaceId, entries: [...entries.slice(0, index + 1), { path: selectedPath }], index: index + 1 });
    }
  }

  useLayoutEffect(() => {
    const viewport = viewportRef.current;
    if (!viewport || isLoading || !visit || visit.path !== selectedPath || navigationState.spaceId !== spaceId) return;

    viewport.scrollTop = positions.current.get(visit) ?? 0;
    const opener = nextVisit && itemsRef.current.get(nextVisit.path);
    if (opener) {
      opener.focus({ preventScroll: true });
      const bounds = viewport.getBoundingClientRect();
      const row = opener.getBoundingClientRect();
      if (row.bottom <= bounds.top || row.top >= bounds.bottom) {
        viewport.scrollTop += row.top - bounds.top;
        revealOpener(nextVisit.path);
      }
    } else if (nextVisit) {
      revealOpener(nextVisit.path);
    }
    const remember = () => {
      if (!viewport.hidden) positions.current.set(visit, viewport.scrollTop);
    };
    viewport.addEventListener('scroll', remember);
    return () => viewport.removeEventListener('scroll', remember);
  }, [isLoading, itemsRef, navigationState.spaceId, nextVisit, selectedPath, spaceId, viewportRef, visit]);

  const goBack = useCallback(() => {
    if (navigationState.index > 0) {
      const nextIndex = navigationState.index - 1;
      const targetPath = navigationState.entries[nextIndex].path;
      setNavigationState((prev) => ({ ...prev, pendingIndex: nextIndex }));
      onNavigate(targetPath);
      return;
    }

    if (!incomingSearchQuery) {
      return;
    }

    onNavigateSearch(incomingSearchQuery);
  }, [incomingSearchQuery, navigationState, onNavigate, onNavigateSearch]);

  const goForward = useCallback(() => {
    if (navigationState.index < 0 || navigationState.index >= navigationState.entries.length - 1) {
      return;
    }
    const nextIndex = navigationState.index + 1;
    const targetPath = navigationState.entries[nextIndex].path;
    setNavigationState((prev) => ({ ...prev, pendingIndex: nextIndex }));
    onNavigate(targetPath);
  }, [navigationState, onNavigate]);

  const canGoBack = navigationState.index > 0 || (!isSearchMode && Boolean(incomingSearchQuery));
  const canGoForward = navigationState.index >= 0 && navigationState.index < navigationState.entries.length - 1;

  return {
    canGoBack,
    canGoForward,
    goBack,
    goForward,
  };
}
