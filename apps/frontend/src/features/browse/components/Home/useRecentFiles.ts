import { useEffect, useState } from 'react';
import { apiFetch } from '@/api/client';
import type { FileProgress } from '../../hooks/useFileProgress';
import type { SearchFileResult } from '@/features/search/types';

export type RecentKind = 'added' | 'opened';
export interface RecentFile extends SearchFileResult { eventTime: string }
type ListKind = RecentKind | 'continue';
type ListFile<K> = K extends 'continue' ? RecentFile & FileProgress : RecentFile;
type Result<K> = { kind: K; files: ListFile<K>[]; failed?: boolean };

export function useRecentFiles<K extends ListKind>(kind: K, canRead: boolean, revisions: string, viewing = false) {
  const [result, setResult] = useState<Result<K>>();
  const [retry, setRetry] = useState(0);

  const suspendRefresh = viewing && result?.kind === kind;

  useEffect(() => {
    if (!canRead) return;
    let request: AbortController | undefined;
    async function load() {
      if (document.hidden) return;
      request?.abort();
      const controller = new AbortController();
      request = controller;
      try {
        const response = await apiFetch('/api/library/recent?kind=' + kind, {
          signal: controller.signal, cache: 'no-store',
        });
        if (!response.ok) {
          if (response.status === 401 || response.status === 403) {
            if (!controller.signal.aborted) setResult({ kind, files: [], failed: true });
            return;
          }
          throw new Error('Recent files unavailable');
        }
        const data: { items: ListFile<K>[] } = await response.json();
        if (!controller.signal.aborted) setResult({ kind, files: data.items });
      } catch {
        if (!controller.signal.aborted) setResult(previous => ({
          kind, files: previous?.kind === kind ? previous.files : [], failed: true,
        }));
      }
    }
    window.addEventListener('cohesion:space-access-denied', load);
    if (suspendRefresh) return () => {
      request?.abort();
      window.removeEventListener('cohesion:space-access-denied', load);
    };
    void load();
    // Another device can update personal history without changing a space revision.
    const timer = kind !== 'added' ? window.setInterval(load, 15000) : undefined;
    document.addEventListener('visibilitychange', load);
    window.addEventListener('focus', load);
    if (kind === 'continue') window.addEventListener('cohesion:progress-saved', load);
    if (kind === 'opened') window.addEventListener('cohesion:recent-opened', load);
    return () => {
      request?.abort();
      window.clearInterval(timer);
      document.removeEventListener('visibilitychange', load);
      window.removeEventListener('focus', load);
      window.removeEventListener('cohesion:space-access-denied', load);
      window.removeEventListener('cohesion:recent-opened', load);
      window.removeEventListener('cohesion:progress-saved', load);
    };
  }, [canRead, kind, revisions, retry, suspendRefresh]);
  return { result: canRead && result?.kind === kind ? result : undefined, reload: () => setRetry(value => value + 1) };
}
