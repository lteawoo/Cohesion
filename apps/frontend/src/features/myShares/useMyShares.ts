import { useCallback, useEffect, useRef, useState } from 'react';
import { listMyShares } from './api';
import type { MyShare, ShareChange, ShareView } from './api';
import { expiringSoonMs, minuteMs, shareDeadline } from './shareTime';

export function useMyShares(view: ShareView) {
  const [items, setItems] = useState<MyShare[] | null>(null);
  const [error, setError] = useState(false);
  const [now, setNow] = useState(Date.now);
  const request = useRef<AbortController | null>(null);

  const reload = useCallback(() => {
    request.current?.abort();
    const controller = new AbortController();
    request.current = controller;
    void listMyShares(view, controller.signal).then(
      (result) => {
        if (controller.signal.aborted) return;
        setNow(Date.now());
        setItems(result);
        setError(false);
      },
      () => {
        if (controller.signal.aborted) return;
        setItems(null);
        setError(true);
      },
    );
  }, [view]);

  const refresh = useCallback(() => {
    setNow(Date.now());
    reload();
  }, [reload]);

  useEffect(() => {
    reload();
    const onVisible = () => {
      if (!document.hidden) refresh();
    };
    window.addEventListener('focus', refresh);
    window.addEventListener('pageshow', refresh);
    window.addEventListener('cohesion:space-access-denied', refresh);
    document.addEventListener('visibilitychange', onVisible);
    const refreshInterval = window.setInterval(onVisible, minuteMs);
    return () => {
      request.current?.abort();
      window.removeEventListener('focus', refresh);
      window.removeEventListener('pageshow', refresh);
      window.removeEventListener('cohesion:space-access-denied', refresh);
      document.removeEventListener('visibilitychange', onVisible);
      window.clearInterval(refreshInterval);
    };
  }, [refresh, reload]);

  useEffect(() => {
    let nextDeadline = Infinity;
    for (const item of items ?? []) {
      const deadline = shareDeadline(item);
      if (deadline > now) nextDeadline = Math.min(nextDeadline, deadline);
      if ('expires' in item && deadline - expiringSoonMs > now) {
        nextDeadline = Math.min(nextDeadline, deadline - expiringSoonMs);
      }
    }
    const delay = nextDeadline - Date.now();
    if (delay > minuteMs) return;
    const timer = window.setTimeout(refresh, Math.max(0, delay));
    return () => window.clearTimeout(timer);
  }, [items, now, refresh]);

  function applyChange(item: MyShare, change: ShareChange) {
    setItems((previous) => previous?.flatMap((current) => {
      if (current.kind !== item.kind || current.id !== item.id) return [current];
      return change.type === 'edit' ? [{ ...current, expires: change.expires }] : [];
    }) ?? null);
    reload();
  }

  return { items, error, now, reload, applyChange };
}
