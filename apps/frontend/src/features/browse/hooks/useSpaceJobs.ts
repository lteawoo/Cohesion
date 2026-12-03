import { useCallback, useEffect, useEffectEvent, useState } from 'react';
import { apiFetch } from '@/api/client';

export interface SpaceJobs {
  revision: number;
  scanning: boolean;
  offline: boolean;
  discovered: number;
  pending: number;
  running: number;
  completed: number;
  failed: number;
  updatedAt: string;
  folders: { path: string; pending: number; running: number; completed: number; failed: number }[];
  failures: { path: string; reason: string }[];
}

type Snapshot = { spaceId: number; jobs?: SpaceJobs };

export function useSpaceJobs(spaceId: number | undefined, refreshFolder: () => Promise<boolean | void>) {
  const [snapshot, setSnapshot] = useState<Snapshot>();
  const [retryNonce, setRetryNonce] = useState(0);
  const onChange = useEffectEvent(refreshFolder);

  useEffect(() => {
    if (spaceId === undefined) return;
    const abort = new AbortController();
    let revision: number | undefined;
    let timer: number;
    let loading = false;

    const poll = async () => {
      if (loading || abort.signal.aborted || document.hidden) return;
      loading = true;
      let delay = 5000;
      try {
        const response = await apiFetch(`/api/spaces/${spaceId}/jobs`, { signal: abort.signal, cache: 'no-store' });
        if (!response.ok) throw new Error('jobs unavailable');
        const jobs: SpaceJobs = await response.json();
        if (abort.signal.aborted) return;
        setSnapshot({ spaceId, jobs });
        if (!jobs.offline && jobs.revision !== revision) {
          const refreshed = await onChange();
          if (refreshed !== false) revision = jobs.revision;
        }
        if (jobs.scanning || jobs.pending || jobs.running) delay = 2000;
      } catch {
        if (!abort.signal.aborted) setSnapshot({ spaceId });
      } finally {
        loading = false;
        if (!abort.signal.aborted) timer = window.setTimeout(poll, delay);
      }
    };

    const visible = () => {
      window.clearTimeout(timer);
      if (!document.hidden) void poll();
    };
    document.addEventListener('visibilitychange', visible);
    void poll();
    return () => {
      abort.abort();
      window.clearTimeout(timer);
      document.removeEventListener('visibilitychange', visible);
    };
  }, [spaceId, retryNonce]);

  const retry = useCallback(async () => {
    if (spaceId === undefined) return;
    const response = await apiFetch(`/api/spaces/${spaceId}/jobs/retry`, { method: 'POST' });
    if (!response.ok) throw new Error('retry failed');
    window.dispatchEvent(new CustomEvent('cohesion:library-retry', { detail: spaceId }));
    setRetryNonce(value => value + 1);
  }, [spaceId]);

  const current = snapshot?.spaceId === spaceId ? snapshot : undefined;
  return { jobs: current?.jobs, unavailable: !!current && !current.jobs, retry };
}
