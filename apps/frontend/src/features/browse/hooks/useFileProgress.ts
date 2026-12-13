import { useCallback, useContext, useEffect, useMemo, useRef, useState, useSyncExternalStore } from 'react';
import { apiFetch } from '@/api/client';
import { AuthContext } from '@/features/auth/context';
import type { FileNode } from '../types';

export type ProgressFile = Pick<FileNode, 'path' | 'size' | 'modTime'> & { spaceId: number };
export interface FileProgress {
  kind: 'video' | 'page';
  position: number;
  total: number;
}

interface Entry {
  account: number;
  file: ProgressFile;
  key: string;
  readers: number;
  revision: number;
  value: FileProgress | null;
  reading?: Promise<void>;
  writing?: Promise<void>;
  sourceRevision?: string;
}

const endpoint = '/api/library/progress';
const batchSize = 100;
const entries = new Map<string, Entry>();
const listeners = new Set<() => void>();
let snapshot = 0;

function subscribe(listener: () => void) {
  listeners.add(listener);
  return () => { listeners.delete(listener); };
}
function notify() {
  snapshot++;
  for (const listener of listeners) listener();
}

function fileKey(account: number, { spaceId, path, size, modTime }: ProgressFile) {
  // Folder and index responses can express the same instant in different time zones.
  // Date.parse alone would discard sub-millisecond changes made on the host.
  const millis = Date.parse(modTime);
  const fraction = modTime.match(/\.(\d+)/)?.[1] ?? '';
  const version = Number.isNaN(millis) ? modTime : [millis, fraction.padEnd(9, '0').slice(3)];
  return JSON.stringify([account, spaceId, path, size, version]);
}

function entryFor(account: number, file: ProgressFile) {
  const key = fileKey(account, file);
  const existing = entries.get(key);
  if (existing) return existing;
  const entry: Entry = { key, account, file, readers: 0, revision: 0, value: null };
  entries.set(key, entry);
  return entry;
}

function evictUnused(entry: Entry) {
  if (!entry.readers && !entry.writing && !entry.reading && entries.get(entry.key) === entry) entries.delete(entry.key);
}

function headers(account: number) {
  return { 'Content-Type': 'application/json', 'X-Cohesion-Account': String(account) };
}

// Share in-flight reads across views. Keep entries only while a view uses them or a write is pending.
async function readBatch(batch: Entry[]) {
  const account = batch[0].account;
  const revisions = batch.map(entry => entry.revision);
  try {
    const response = await apiFetch(endpoint + '/query', {
      method: 'POST', headers: headers(account), cache: 'no-store',
      body: JSON.stringify({ files: batch.map(entry => entry.file) }),
      signal: AbortSignal.timeout(4000),
    });
    if (!response.ok && response.status !== 403 && response.status !== 401) return;
    const items: (ProgressFile & FileProgress)[] = response.ok ? (await response.json()).items : [];
    const found = new Map(items.map(item => [
      fileKey(account, item), { kind: item.kind, position: item.position, total: item.total },
    ]));
    for (const [index, entry] of batch.entries()) {
      if (entry.revision === revisions[index]) entry.value = found.get(entry.key) ?? null;
    }
    notify();
  } catch {
    // A slow or offline progress service must still let the user open the original file.
  } finally {
    for (const entry of batch) {
      entry.reading = undefined;
      evictUnused(entry);
    }
  }
}

function refresh(watched: Entry[]) {
  const pending = new Set<Promise<void>>();
  const missing = watched.filter(entry => {
    if (entry.reading) pending.add(entry.reading);
    return !entry.writing && !entry.reading;
  });
  for (let i = 0; i < missing.length; i += batchSize) {
    const batch = missing.slice(i, i + batchSize);
    const request = readBatch(batch);
    for (const entry of batch) entry.reading = request;
    pending.add(request);
  }
  return Promise.all(pending);
}

function release(watched: Entry[]) {
  for (const entry of watched) {
    entry.readers--;
    evictUnused(entry);
  }
}

function saveProgress(account: number, file: ProgressFile, sourceRevision: string, kind: FileProgress['kind'], position: number, total: number) {
  if (!Number.isFinite(position) || !Number.isFinite(total) || total <= 0 || position < 0) return;
  if ((kind === 'page' && position === 1) || (kind === 'video' && position >= total)) position = 0;
  const entry = entryFor(account, file);
  if (entry.sourceRevision && entry.sourceRevision !== sourceRevision) return;
  entry.sourceRevision = sourceRevision;
  const progress = { kind, position, total };
  entry.value = position ? progress : null;
  const revision = ++entry.revision;
  notify();

  async function write() {
    // Several page turns can arrive while the server is still acknowledging the first one.
    if (entry.revision !== revision) return;
    const response = await apiFetch(endpoint, {
      method: 'PUT', headers: headers(account), keepalive: true,
      body: JSON.stringify({ ...file, ...progress, revision: sourceRevision }),
    });
    if (!response.ok) throw new Error('Progress write failed');
    window.dispatchEvent(new Event('cohesion:progress-saved'));
  }
  const request = entry.writing ? entry.writing.then(write) : write();
  entry.writing = request.then(
    () => finish(false),
    () => finish(true),
  );
  function finish(failed: boolean) {
    if (entry.revision !== revision) return;
    entry.writing = undefined;
    if (failed && entry.readers) {
      entry.value = null;
      notify();
      void refresh([entry]);
    }
    evictUnused(entry);
  }
}

function useProgressAccount() {
  const user = useContext(AuthContext)?.user;
  return user?.permissions.includes('file.read') ? user.id : undefined;
}

export function useFileProgress(files: readonly ProgressFile[]) {
  const account = useProgressAccount();
  // Some views derive fresh arrays on selection or resize. Only the requested identities
  // should trigger a query, and only the four public identity fields belong in its payload.
  const signature = useMemo(() => JSON.stringify(
    files.map(({ spaceId, path, size, modTime }) => [spaceId, path, size, modTime]),
  ), [files]);
  const targets = useMemo(() => {
    const rows: [number, string, number, string][] = JSON.parse(signature);
    return new Map(rows.map(([spaceId, path, size, modTime]) => [
      JSON.stringify([spaceId, path]), { spaceId, path, size, modTime },
    ]));
  }, [signature]);

  useSyncExternalStore(subscribe, () => snapshot);
  const watched = useRef(new Map<string, Entry>());
  useEffect(() => {
    const remaining = new Set(watched.current.keys());
    const added: Entry[] = [];
    if (account !== undefined) {
      for (const file of targets.values()) {
        const key = fileKey(account, file);
        if (remaining.delete(key)) continue;
        const entry = entryFor(account, file);
        entry.readers++;
        watched.current.set(key, entry);
        added.push(entry);
      }
    }
    for (const key of remaining) {
      release([watched.current.get(key)!]);
      watched.current.delete(key);
    }
    if (!document.hidden && added.length) void refresh(added);
  }, [account, targets]);

  useEffect(() => {
    const active = watched.current;
    const load = () => { if (!document.hidden) void refresh([...active.values()]); };
    window.addEventListener('focus', load);
    document.addEventListener('visibilitychange', load);
    return () => {
      window.removeEventListener('focus', load);
      document.removeEventListener('visibilitychange', load);
      release([...active.values()]);
      active.clear();
    };
  }, []);

  return (spaceId: number, path: string): FileProgress | undefined => {
    const file = targets.get(JSON.stringify([spaceId, path]));
    if (account === undefined || !file) return;
    return entries.get(fileKey(account, file))?.value ?? undefined;
  };
}

// Keep only the most recent unsynced video in this tab. Never use a path alone
// to resume a replacement file, or send a preview token as a write credential.
interface LocalVideo { key: string; revision: string; progress: FileProgress }
let lastVideo: LocalVideo | undefined;

export function useViewerProgress(spaceId: number, file: Pick<FileNode, 'path' | 'size' | 'modTime'>, enabled: boolean, videoRevision?: string) {
  const account = useProgressAccount();
  const { path, size, modTime } = file;
  const identity = useMemo(() => ({ spaceId, path, size, modTime }), [spaceId, path, size, modTime]);
  const key = enabled && account !== undefined ? fileKey(account, identity) : null;
  const [loaded, setLoaded] = useState<{
    key: string;
    sourceRevision?: string;
    initial: FileProgress | null;
    local?: LocalVideo | null;
  } | null>(null);
  if (loaded && loaded.key !== key) setLoaded(null);

  useEffect(() => {
    if (!key || account === undefined) return;
    const controller = new AbortController();
    const timer = window.setTimeout(() => controller.abort(), 4000);
    let active = true;
    const entry = entryFor(account, identity);
    entry.readers++;
    const versionAtOpen = entry.revision;
    const writingAtOpen = Boolean(entry.writing);
    async function open() {
      let initial: FileProgress | null = null;
      let sourceRevision: string | undefined;
      // Only an authorized response without a revision permits tab-local progress.
      let local: LocalVideo | null | undefined;
      try {
        const query = () => apiFetch(endpoint + '/query', {
          method: 'POST', headers: headers(entry.account), cache: 'no-store', signal: controller.signal,
          body: JSON.stringify({ files: [identity], viewer: true }),
        });
        // A missing revision disables saves for this entire viewing session.
        // Retry a transient failure once within the original four-second deadline.
        let response = await query().catch(() => null);
        if (active && !controller.signal.aborted && (!response || response.status >= 500)) {
          response = await query();
        }
        if (!response) return;
        if (response.ok && active) {
          const data: { revision?: string; items: (ProgressFile & FileProgress)[] } = await response.json();
          if (active && !data.revision) local = lastVideo?.key === entry.key ? lastVideo : null;
          if (active && data.revision) {
            sourceRevision = data.revision;
            const saved = data.items.find(item => fileKey(entry.account, item) === entry.key);
            if (entry.sourceRevision === sourceRevision && (writingAtOpen || entry.revision !== versionAtOpen)) {
              initial = entry.value;
            } else if (saved) {
              initial = { kind: saved.kind, position: saved.position, total: saved.total };
            }
            entry.sourceRevision = sourceRevision;
          }
        }
      } catch {
        // Opening the file still works when progress or its revision cannot be read.
      } finally {
        clearTimeout(timer);
        if (active) setLoaded({ key: entry.key, sourceRevision, initial, local });
      }
    }
    void open();
    return () => {
      active = false;
      clearTimeout(timer);
      controller.abort();
      release([entry]);
    };
  }, [account, identity, key]);

  const sourceRevision = loaded?.key === key ? loaded?.sourceRevision : undefined;
  const local = loaded?.key === key ? loaded?.local : undefined;
  const save = useCallback((kind: FileProgress['kind'], position: number, total: number) => {
    if (account === undefined || !key) return;
    if (sourceRevision) {
      if (lastVideo?.key === key) lastVideo = undefined;
      saveProgress(account, identity, sourceRevision, kind, position, total);
    } else if (local !== undefined && kind === 'video' && videoRevision) {
      if (position > 0 && position < total) {
        lastVideo = { key, revision: videoRevision, progress: { kind, position, total } };
      } else if (lastVideo?.key === key && lastVideo.revision === videoRevision) {
        lastVideo = undefined;
      }
    }
  }, [account, identity, key, local, sourceRevision, videoRevision]);

  const initial = local && local.revision === videoRevision ? local.progress : loaded?.initial;
  return { ready: !key || loaded?.key === key, initial: loaded?.key === key ? initial ?? null : null, save };
}
