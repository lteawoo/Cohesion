import { useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { apiFetch } from '@/api/client';
import { useAuth } from '@/features/auth/useAuth';
import { useBrowseStore } from '@/stores/browseStore';
import { useSpaceStore } from '@/stores/spaceStore';
import type { Job } from './model';

const endpoint = '/api/library/storage';

interface Snapshot {
  scope: string;
  job?: Job;
  busy: boolean;
  error: string;
  result: string;
  pollError: boolean;
}

function initial(scope: string): Snapshot {
  return { scope, busy: false, error: '', result: '', pollError: false };
}

// The explorer task panel only needs counters. Never retain report paths in transfer history.
export function useStorageJob(summary = false) {
  const { t } = useTranslation();
  const { user } = useAuth();
  const spaces = useSpaceStore((s) => s.spaces);
  const waiting = useSpaceStore((s) => s.spaces.length === 0 && s.isLoading);
  const scope =
    user?.permissions.includes('file.read') && user.permissions.includes('space.read')
      ? JSON.stringify([
          user.id,
          user.permissions.includes('file.write'),
          spaces.map((s) => [s.id, s.can_write_files]),
        ])
      : '';
  const [state, setState] = useState(() => initial(scope));
  const request = useRef<AbortController | null>(null);
  const [revision, setRevision] = useState(0);
  if (state.scope !== scope) setState(initial(scope));

  useEffect(() => {
    if (!scope || waiting) return;
    const controller = new AbortController();
    request.current = controller;
    let timer: number;
    let loading = false;
    let previous: Job | undefined;
    async function read(brief: boolean): Promise<Job | undefined> {
      const response = await apiFetch(endpoint + (brief ? '?summary=1' : ''), {
        signal: controller.signal,
        cache: 'no-store',
      });
      if (controller.signal.aborted) return;
      if (response.status === 401 || response.status === 403) {
        previous = undefined;
        setState({ ...initial(scope), error: 'retry' });
        return;
      }
      if (!response.ok) throw Error();
      return response.json();
    }
    async function poll() {
      if (controller.signal.aborted || loading || document.hidden) return;
      loading = true;
      clearTimeout(timer);
      try {
        let job = await read(summary || !!previous);
        if (controller.signal.aborted || !job) return;
        if (previous && previous.id !== job.id) {
          setState(initial(scope));
        }
        if (!summary && job.state === 'ready' && !job.report) {
          job = previous?.id === job.id && previous.report ? previous : await read(false);
          if (controller.signal.aborted || !job) return;
        }
        if (previous !== job) setState((prev) => ({ ...prev, job, busy: false, pollError: false }));
        previous = job;
        if (job.state === 'running' || job.state === 'ready')
          timer = window.setTimeout(poll, job.state === 'running' ? 1200 : 60000);
      } catch {
        if (!controller.signal.aborted) {
          previous = undefined;
          setState({ ...initial(scope), pollError: true });
          timer = window.setTimeout(poll, 4000);
        }
      } finally {
        loading = false;
      }
    }
    document.addEventListener('visibilitychange', poll);
    window.addEventListener('focus', poll);
    timer = window.setTimeout(poll, 0);
    return () => {
      controller.abort();
      request.current?.abort();
      clearTimeout(timer);
      document.removeEventListener('visibilitychange', poll);
      window.removeEventListener('focus', poll);
    };
  }, [scope, summary, revision, waiting]);

  async function run(method: string, items?: number[], keepers?: number[]) {
    if (!scope || state.busy) return;
    const job = state.job;
    if (items && !job?.report) return;
    request.current?.abort();
    const controller = new AbortController();
    request.current = controller;
    setState((prev) => ({ ...prev, busy: true, error: '', result: '', pollError: false }));
    try {
      const query = new URLSearchParams();
      if (summary) query.set('summary', '1');
      if (method === 'DELETE' && job) query.set('id', job.id);
      const response = await apiFetch(
        endpoint + (items ? '/trash' : '') + (query.size ? '?' + query : ''),
        {
          method,
          signal: controller.signal,
          headers: { 'Content-Type': 'application/json' },
          body: items ? JSON.stringify({ id: job?.id, items, keepers }) : undefined,
        },
      );
      if (controller.signal.aborted) return;
      if (!response.ok) {
        const error = response.status === 409 && !items && method === 'POST' ? 'busy' : 'retry';
        setState((prev) => ({
          ...prev,
          error,
          job: response.status === 403 || items ? undefined : prev.job,
        }));
        return;
      }
      if (items && job?.report) {
        const data: { moved: number[]; skipped: number[] } = await response.json();
        if (controller.signal.aborted) return;
        const files = job.report.files;
        if (data.moved.length) useBrowseStore.getState().invalidateTree();
        const result = [
          t('storage.moved') +
            ' ' +
            data.moved.length +
            ' · ' +
            t('storage.skipped') +
            ' ' +
            data.skipped.length,
          ...[...data.skipped, ...data.moved].map((i) => {
            const f = files[i];
            return (
              (data.skipped.includes(i) ? '× ' : '✓ ') +
              spaces.find((s) => s.id === f.spaceId)?.space_name +
              ' / ' +
              f.path
            );
          }),
        ].join('\n');
        setState((prev) => ({ ...prev, result }));
      } else {
        const next: Job = await response.json();
        if (!controller.signal.aborted) setState((prev) => ({ ...prev, job: next }));
      }
    } catch {
      if (!controller.signal.aborted) setState((prev) => ({ ...prev, error: 'retry' }));
    } finally {
      if (!controller.signal.aborted) {
        if (!items) setState((prev) => ({ ...prev, busy: false }));
        setRevision((n) => n + 1);
      }
    }
  }
  return { ...state, run };
}
