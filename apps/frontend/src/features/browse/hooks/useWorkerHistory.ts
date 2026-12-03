import { useEffect, useState } from 'react';
import { useAuth } from '@/features/auth/useAuth';
import type { LibraryJob } from './useLibraryActivity';

const retentionMs = 60 * 60 * 1000;

function resultKey(job: LibraryJob) {
  return JSON.stringify([job.id, job.finishedAt]);
}

function loadHidden(prefix: string) {
  const keys = new Set<string>();
  if (!prefix) return keys;
  try {
    for (let i = localStorage.length - 1; i >= 0; i--) {
      const key = localStorage.key(i);
      if (!key?.startsWith(prefix)) continue;
      if (Number(localStorage.getItem(key)) > Date.now()) keys.add(key.slice(prefix.length));
      else localStorage.removeItem(key);
    }
  } catch {
    // Storage restrictions still allow in-memory dismissal.
  }
  return keys;
}

export function useWorkerHistory(recent: LibraryJob[]) {
  const { user } = useAuth();
  const prefix = user ? `cohesion.dismissed-jobs.${user.id}.` : '';
  const [saved, setSaved] = useState(() => ({ prefix, keys: loadHidden(prefix) }));
  if (saved.prefix !== prefix) setSaved({ prefix, keys: loadHidden(prefix) });

  useEffect(() => {
    const sync = (event: StorageEvent) => {
      if (prefix && (!event.key || event.key.startsWith(prefix))) setSaved({ prefix, keys: loadHidden(prefix) });
    };
    window.addEventListener('storage', sync);
    return () => window.removeEventListener('storage', sync);
  }, [prefix]);

  const recentJobs = recent.filter(job => saved.prefix !== prefix || !saved.keys.has(resultKey(job)));
  const dismiss = (jobs: LibraryJob[]) => {
    if (!prefix || !jobs.length) return;
    const keys = jobs.map(resultKey);
    try {
      // Per-result keys let two tabs dismiss different results concurrently.
      const expires = String(Date.now() + retentionMs);
      for (const key of keys) localStorage.setItem(prefix + key, expires);
      loadHidden(prefix);
    } catch { /* Keep the local view usable when storage is unavailable. */ }
    setSaved(previous => ({ prefix, keys: new Set([...(previous.prefix === prefix ? previous.keys : []), ...keys]) }));
  };
  return { recentJobs, dismissJob: (id: string) => dismiss(recentJobs.filter(job => job.id === id)), clearJobs: () => dismiss(recentJobs) };
}
