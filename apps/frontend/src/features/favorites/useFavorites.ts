import { useCallback, useEffect, useMemo, useState } from 'react';
import { apiFetch } from '@/api/client';
import { useAuth } from '@/features/auth/useAuth';
import type { SearchFileResult } from '@/features/search/types';
import { useBrowseStore } from '@/stores/browseStore';
import { useSpaceStore } from '@/stores/spaceStore';

const endpoint = '/api/library/favorites';
const changed = 'cohesion:favorites-changed';
const empty: SearchFileResult[] = [];
export const favoriteKey = (spaceId: number, path: string) => spaceId + '::' + path;
type Snapshot = { account: number; items: SearchFileResult[]; failed?: boolean };

export function useFavorites(enabled = true) {
  const { user } = useAuth();
  const account = enabled && user?.permissions.includes('file.read') ? user.id : undefined;
  const spaces = useSpaceStore(state => state.spaces);
  const revision = useBrowseStore(state => state.treeRefreshVersion);
  const [snapshot, setSnapshot] = useState<Snapshot>();
  const [retry, setRetry] = useState(0);
  const reload = useCallback(() => setRetry(value => value + 1), []);
  useEffect(() => {
    if (account === undefined) return;
    let controller: AbortController | undefined;
    async function load() {
      if (account === undefined || document.hidden) return;
      controller?.abort();
      const current = new AbortController();
      controller = current;
      try {
        const response = await apiFetch(endpoint, { signal: current.signal, cache: 'no-store' });
        if (response.status === 401 || response.status === 403) {
          if (!current.signal.aborted) setSnapshot({ account, items: [], failed: true });
          return;
        }
        if (!response.ok) throw new Error('Favorites unavailable');
        const data: { items: SearchFileResult[] } = await response.json();
        if (!current.signal.aborted) setSnapshot({ account, items: data.items });
      } catch {
        if (!current.signal.aborted) setSnapshot(previous => ({
          account, items: previous?.account === account ? previous.items : [], failed: true,
        }));
      }
    }
    void load();
    const timer = window.setInterval(load, 30_000);
    document.addEventListener('visibilitychange', load);
    window.addEventListener('focus', load);
    window.addEventListener(changed, load);
    window.addEventListener('cohesion:space-access-denied', load);
    return () => {
      controller?.abort();
      window.clearInterval(timer);
      document.removeEventListener('visibilitychange', load);
      window.removeEventListener('focus', load);
      window.removeEventListener(changed, load);
      window.removeEventListener('cohesion:space-access-denied', load);
    };
  }, [account, revision, retry]);
  const current = account !== undefined && snapshot?.account === account ? snapshot : undefined;
  const items = useMemo(() => {
    if (!current) return empty;
    const readable = new Set(spaces.map(space => space.id));
    return current.items.filter(file => readable.has(file.spaceId));
  }, [current, spaces]);
  const keys = useMemo(() => new Set(items.map(item => favoriteKey(item.spaceId, item.path))), [items]);
  const isFavorite = (spaceId: number, path: string) => keys.has(favoriteKey(spaceId, path));
  const setFavorite = useCallback(async (spaceId: number, path: string, pinned: boolean) => {
    const response = await apiFetch(endpoint, {
      method: pinned ? 'PUT' : 'DELETE', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ spaceId, path }),
    });
    if (!response.ok) throw new Error('Favorite update failed');
    window.dispatchEvent(new Event(changed));
  }, []);
  return { items, ready: !!current && !current.failed, failed: !!current?.failed, reload, isFavorite, setFavorite };
}
