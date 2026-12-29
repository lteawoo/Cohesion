import { useCallback, useEffect, useEffectEvent, useLayoutEffect, useMemo, useRef } from 'react';
import { Outlet, useBlocker, useLocation, type BlockerFunction } from 'react-router';
import { DraftHistoryContext, useDiscardChanges } from './useDiscardChanges';

export default function DraftHistoryGuard() {
  // Settings and the indexing dialog can both have drafts. The router supports one blocker.
  const drafts = useRef(0);
  const confirming = useRef(false);
  const history = useMemo(() => ({
    register() {
      drafts.current++;
      return () => { drafts.current--; };
    },
    setConfirming(open: boolean) { confirming.current = open; },
  }), []);
  const confirmDiscard = useDiscardChanges(false);
  const location = useLocation();
  const restoring = useRef(false);
  useLayoutEffect(() => {
    // React Router expects the next popstate after a blocked POP to be its
    // return to this entry. A second queued traversal can interrupt that return.
    const origin = window.history.state?.idx;
    const finishReturn = (event: PopStateEvent) => {
      if (!restoring.current) return;
      const arrived = event.state?.idx;
      if (Number.isInteger(origin) && Number.isInteger(arrived) && arrived !== origin) {
        event.stopImmediatePropagation();
        window.history.go(origin - arrived);
        return;
      }
      restoring.current = false;
    };
    window.addEventListener('popstate', finishReturn, true);
    return () => window.removeEventListener('popstate', finishReturn, true);
  }, [location.key]);
  const blocker = useBlocker(useCallback<BlockerFunction>(({ historyAction }) => {
    if (historyAction !== 'POP' || !drafts.current) return false;
    restoring.current = Number.isInteger(window.history.state?.idx);
    return true;
  }, []));
  const ask = useEffectEvent(() => {
    if (blocker.state !== 'blocked') return;
    if (confirming.current) {
      blocker.reset();
      return;
    }
    confirmDiscard(blocker.proceed, true, blocker.reset);
  });

  // Further history clicks while blocked must not open additional prompts.
  useEffect(() => {
    if (blocker.state === 'blocked') ask();
  }, [blocker.state]);

  return <DraftHistoryContext.Provider value={history}><Outlet /></DraftHistoryContext.Provider>;
}
