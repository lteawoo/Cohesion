import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState, type RefObject } from "react";
import { useLocation, useNavigate, useSearchParams } from "react-router";
import { searchFiles } from "@/features/search/api/searchApi";
import { ApiError } from "@/api/error";
import type { SearchFileResult } from "@/features/search/types";
import { useBrowseStore } from "@/stores/browseStore";
import { useSpaceStore } from "@/stores/spaceStore";
import { useTranslation } from "react-i18next";

const MIN_SEARCH_QUERY_LENGTH = 2;
const SEARCH_PAGE_INITIAL_LIMIT = 80;

type SearchAnchor = { path: string; offset: number };

interface SearchPosition {
  anchor?: SearchAnchor;
  key: string;
  top: number;
  count: number;
}

let lastPosition: SearchPosition | undefined;

function appendPage(previous: SearchFileResult[], page: SearchFileResult[], allowed?: number[]) {
  const readable = allowed && new Set(allowed);
  const rows = new Map<string, SearchFileResult>();
  for (const item of [...previous, ...page]) {
    if (!readable || readable.has(item.spaceId)) rows.set(item.spaceId + ':' + item.path, item);
  }
  return [...rows.values()];
}

function resolveBrowsePath(item: SearchFileResult): string {
  return item.isDir ? item.path : item.parentPath;
}

function isAbortError(error: unknown): boolean {
  return error instanceof DOMException && error.name === "AbortError";
}

export interface SearchExplorerSource {
  restoreAnchor?: RefObject<SearchAnchor | undefined>;
  query: string;
  results: SearchFileResult[];
  errorMessage: string | null;
  isSearching: boolean;
  resultCount: number;
  currentLimit: number;
  hasMore: boolean;
  hasEnoughQuery: boolean;
  canLoadMore: boolean;
  loadMore: () => void;
  openResult: (item: SearchFileResult) => void;
}

export function useSearchExplorerSource(enabled: boolean, viewport?: RefObject<HTMLDivElement | null>): SearchExplorerSource {
  const location = useLocation();
  const { t } = useTranslation();
  const [searchParams] = useSearchParams();
  const navigate = useNavigate();
  const spaces = useSpaceStore((state) => state.spaces);
  const setPath = useBrowseStore((state) => state.setPath);

  const query = useMemo(() => searchParams.get("q")?.trim() ?? "", [searchParams]);
  const [results, setResults] = useState<SearchFileResult[]>([]);
  const [isLoading, setIsLoading] = useState(false);
  const [errorMessage, setErrorMessage] = useState<string | null>(null);
  const conditions = searchParams.toString();
  const key = enabled ? conditions : null;
  const [activeKey, setActiveKey] = useState(key);
  const [request, setRequest] = useState<{ after?: string }>({});
  const [nextCursor, setNextCursor] = useState<string>();
  const restore = useRef<SearchPosition | undefined>(undefined);
  const restoreAnchor = useRef<SearchAnchor | undefined>(undefined);
  const entryKey = location.key;
  const returnPosition = location.state?.searchPosition as SearchPosition | undefined;

  if (activeKey !== key) {
    setActiveKey(key);
    setRequest({});
    setNextCursor(undefined);
    setResults([]);
    setErrorMessage(null);
    setIsLoading(false);
  }

  useLayoutEffect(() => {
    if (!enabled || location.state?.viewer) return;
    restore.current = returnPosition ?? (lastPosition?.key === entryKey ? lastPosition : undefined);
  }, [enabled, entryKey, returnPosition, location.state?.viewer]);

  useEffect(() => {
    if (!enabled || query.length < MIN_SEARCH_QUERY_LENGTH) return;
    const controller = new AbortController();
    const { signal } = controller;
    async function fetchPage() {
      setIsLoading(true);
      setErrorMessage(null);
      try {
        const data = await searchFiles(query, SEARCH_PAGE_INITIAL_LIMIT, { signal, conditions, after: request.after });
        if (signal.aborted) return;
        setResults(previous => appendPage(request.after ? previous : [], data.items, data.readableSpaceIds));
        setNextCursor(data.hasMore ? data.nextCursor : undefined);
      } catch (error) {
        if (!signal.aborted && !isAbortError(error)) {
          if (request.after && error instanceof ApiError && error.status === 400) {
            setNextCursor(undefined);
            restore.current = undefined;
            setErrorMessage(t('searchFilters.restart'));
            return;
          }
          setErrorMessage(error instanceof Error ? error.message : t('search.loadResultsFailed'));
        }
      } finally {
        if (!signal.aborted) setIsLoading(false);
      }
    }
    void fetchPage();
    return () => controller.abort();
  }, [enabled, query, conditions, request, t]);

  useLayoutEffect(() => {
    const saved = restore.current;
    if (!enabled || !saved || !viewport?.current || isLoading || !results.length || errorMessage) return;
    if (nextCursor && results.length < saved.count) {
      const frame = requestAnimationFrame(() => setRequest({ after: nextCursor }));
      return () => cancelAnimationFrame(frame);
    }
    viewport.current.scrollTop = saved.top;
    restoreAnchor.current = saved.anchor;
    restore.current = undefined;
  }, [enabled, errorMessage, isLoading, nextCursor, results, viewport]);

  const openResult = useCallback((item: SearchFileResult) => {
    const targetSpace = spaces.find((space) => space.id === item.spaceId);
    if (!targetSpace) return;
    const root = viewport?.current;
    const top = root?.getBoundingClientRect().top ?? 0;
    const first = root && Array.from(root.querySelectorAll<HTMLElement>('[data-explorer-item]'))
      .find(row => row.getBoundingClientRect().bottom > top);
    const position = {
      anchor: first?.dataset.explorerItem ? {
        path: first.dataset.explorerItem, offset: (first.getBoundingClientRect().top - top) / (first.currentCSSZoom || 1),
      } : undefined,
      key: entryKey,
      top: location.state?.viewer?.origin?.top ?? viewport?.current?.scrollTop ?? 0,
      count: results.length,
    };
    lastPosition = position;
    setPath(resolveBrowsePath(item), targetSpace);
    navigate("/", {
      state: { fromSearchQuery: query, fromSearchParams: conditions, searchPosition: position },
    });
  }, [conditions, entryKey, location.state, navigate, query, results.length, setPath, spaces, viewport]);

  const visibleResults = useMemo(() => {
    const visibleSpaceIds = new Set(spaces.map((space) => space.id));
    return results.filter((item) => visibleSpaceIds.has(item.spaceId));
  }, [results, spaces]);

  const hasEnoughQuery = query.length >= MIN_SEARCH_QUERY_LENGTH;
  const isSearching = enabled && hasEnoughQuery && isLoading;
  const resultCount = hasEnoughQuery ? visibleResults.length : 0;
  const hasMore = Boolean(nextCursor);
  const canLoadMore = hasMore && !isSearching;
  const loadMore = useCallback(() => {
    if (!isLoading && (nextCursor || errorMessage)) {
      setRequest({ after: nextCursor });
    }
  }, [isLoading, nextCursor, errorMessage]);

  return {
    query,
    results: visibleResults,
    restoreAnchor,
    errorMessage,
    isSearching,
    resultCount,
    currentLimit: SEARCH_PAGE_INITIAL_LIMIT,
    hasMore,
    hasEnoughQuery,
    canLoadMore,
    loadMore,
    openResult,
  };
}
