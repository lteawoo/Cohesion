import { useCallback, useEffect, useEffectEvent, useMemo, useRef } from 'react';
import { Outlet, useBlocker, type BlockerFunction } from 'react-router';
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
  const blocker = useBlocker(useCallback<BlockerFunction>(
    ({ historyAction }) => historyAction === 'POP' && drafts.current > 0, [],
  ));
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
