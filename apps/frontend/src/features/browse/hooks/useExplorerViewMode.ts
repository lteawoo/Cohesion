import { useSyncExternalStore } from 'react';
import { useAuth } from '@/features/auth/useAuth';
import type { ViewMode } from '../types';

const changed = 'cohesion:explorer-view-change';
const unsaved = new Map<string, ViewMode>();

function subscribe(listener: () => void) {
  window.addEventListener('storage', listener);
  window.addEventListener(changed, listener);
  return () => {
    window.removeEventListener('storage', listener);
    window.removeEventListener(changed, listener);
  };
}

function readMode(key: string): ViewMode {
  const fallback = unsaved.get(key);
  if (fallback) return fallback;
  try {
    return localStorage.getItem(key) === 'table' ? 'table' : 'grid';
  } catch {
    return 'grid';
  }
}

export function useExplorerViewMode(): readonly [ViewMode, (mode: ViewMode) => void] {
  const { user } = useAuth();
  const key = user?.id == null ? null : 'cohesion.explorer.view.' + user.id;
  const mode = useSyncExternalStore(subscribe, () => key ? readMode(key) : 'grid');
  function setMode(next: ViewMode) {
    if (!key) return;
    try {
      localStorage.setItem(key, next);
      unsaved.delete(key);
    } catch {
      unsaved.set(key, next);
    }
    window.dispatchEvent(new Event(changed));
  }
  return [mode, setMode];
}
