import { clearConnections, publishConnections, useConnectionStore, type Connection } from '@/stores/connectionStore';
import { useEffect, useEffectEvent, useState } from 'react';
import { apiFetch } from '@/api/client';
import { useAuth } from '@/features/auth/useAuth';
import { useSpaceStore } from '@/stores/spaceStore';

export interface LibraryJob {
  eta?: number;
  id: string;
  spaceId: number;
  spaceName: string;
  kind: 'scan' | 'thumbnail';
  status: 'running' | 'queued' | 'paused' | 'completed' | 'partial' | 'failed';
  scope: string;
  currentPath: string;
  discovered: number;
  total: number;
  completed: number;
  failed: number;
  failurePaths: string[];
  failureReasons?: Record<string, string>;
  startedAt: string;
  finishedAt?: string;
}

export interface LibraryActivity {
  adminAlerts?: number;
  spaces: { spaceId: number; spaceName: string; revision: number; previewRevision: number; offline: boolean; connection?: Connection; unresolved?: number; paused?: boolean }[];
  active: LibraryJob[];
  recent: LibraryJob[];
}

interface Snapshot {
  access: string | null;
  report?: LibraryActivity;
  unavailable?: boolean;
}

function previewsChanged(spaceId: number) {
  window.dispatchEvent(new CustomEvent('cohesion:previews-changed', { detail: spaceId }));
}

export function useLibraryActivity(spaceId: number | undefined, refreshFolder: () => Promise<boolean | void>) {
  const { user } = useAuth();
  const readableSpaces = useSpaceStore(state => state.spaces.map(space => space.id).join(','));
  const access = user?.permissions.includes('file.read') ? JSON.stringify([user.id, readableSpaces]) : null;
  const [snapshot, setSnapshot] = useState<Snapshot>({ access });
  if (snapshot.access !== access) setSnapshot({ access });
  const refreshSelection = useEffectEvent(async (report: LibraryActivity, revisions: Map<number, number>) => {
    const selected = report.spaces.find(space => space.spaceId === spaceId);
    if (!selected || selected.offline || selected.revision === revisions.get(selected.spaceId)) return;
    if (await refreshFolder() !== false) revisions.set(selected.spaceId, selected.revision);
  });

  useEffect(() => {
    if (!access) return;
    const abort = new AbortController();
    const revisions = new Map<number, number>();
    let previews = new Map<number, number>();
    let timer: number;
    let loading = false;
    const poll = async () => {
      if (loading || abort.signal.aborted || document.hidden) return;
      loading = true;
      let delay = 5000;
      try {
        const pending = useConnectionStore.getState().pending;
        const response = await apiFetch('/api/library/activity', { signal: abort.signal, cache: 'no-store' });
        if (abort.signal.aborted) return;
        if (!response.ok) {
          if (response.status === 401 || response.status === 403) {
            previews.forEach((_, id) => previewsChanged(id));
            previews.clear();
            revisions.clear();
            clearConnections();
          }
          throw new Error('Activity unavailable');
        }
        const report: LibraryActivity = await response.json();
        if (abort.signal.aborted) return;
        publishConnections(report.spaces, pending, report.adminAlerts);
        setSnapshot({ access, report });
        if (useConnectionStore.getState().pending.size || report.active.some(job => job.status !== 'paused')) delay = 2000;
        const nextPreviews = new Map(report.spaces.map(space => [space.spaceId, space.previewRevision]));
        previews.forEach((_, id) => {
          if (!nextPreviews.has(id)) {
            previewsChanged(id);
            revisions.delete(id);
          }
        });
        for (const space of report.spaces) {
          if (space.offline) revisions.delete(space.spaceId);
          if (previews.get(space.spaceId) !== space.previewRevision) {
            previewsChanged(space.spaceId);
          }
        }
        previews = nextPreviews;
        await refreshSelection(report, revisions);
      } catch {
        if (!abort.signal.aborted) setSnapshot({ access, unavailable: true });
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
      clearConnections();
      previews.forEach((_, id) => previewsChanged(id));
      window.clearTimeout(timer);
      document.removeEventListener('visibilitychange', visible);
    };
  }, [access]);

  return {
    report: snapshot.report,
    unavailable: snapshot.unavailable,
    loading: !!access && !snapshot.report && !snapshot.unavailable,
  };
}
