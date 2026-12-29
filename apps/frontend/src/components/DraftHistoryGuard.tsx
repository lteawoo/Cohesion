import { useCallback, useEffect, useEffectEvent, useLayoutEffect, useMemo, useRef } from 'react';
import { Outlet, useBlocker, useLocation, type BlockerFunction } from 'react-router';
import { DraftHistoryContext, useDiscardChanges } from './useDiscardChanges';

// Install before createBrowserRouter. At the window target, Chrome can call
// popstate listeners in registration order even when capture is requested.
function watchHistoryReturns() {
  let target: number | undefined;
  window.addEventListener('popstate', event => {
    if (target === undefined) return;
    const arrived = event.state?.idx;
    // React Router expects the next POP to be its return to the draft. A
    // queued second traversal can replace that return before it reaches us.
    if (Number.isInteger(arrived) && arrived !== target) {
      event.stopImmediatePropagation();
      window.history.go(target - arrived);
      return;
    }
    target = undefined;
  });
  return (index: number) => { target = index; };
}

const expectReturn = watchHistoryReturns();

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
  const currentIndex = useRef<number | undefined>(undefined);
  useLayoutEffect(() => {
    currentIndex.current = window.history.state?.idx;
  }, [location.key]);
  const blocker = useBlocker(useCallback<BlockerFunction>(({ historyAction }) => {
    if (historyAction !== 'POP' || !drafts.current) return false;
    const index = currentIndex.current;
    if (index !== undefined && Number.isInteger(window.history.state?.idx)) expectReturn(index);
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
