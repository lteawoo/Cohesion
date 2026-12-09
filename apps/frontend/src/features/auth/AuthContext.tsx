import { useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import { type AuthUser, login as loginApi, logout as logoutApi, me } from '@/api/auth';
import { useSpaceStore } from '@/stores/spaceStore';
import { useBrowseStore } from '@/stores/browseStore';
import { useContextMenuStore } from '@/stores/contextMenuStore';
import { setTransferAccount, suspendTransferAccount, useTransferCenterStore } from '@/stores/transferCenterStore';
import { AuthContext, type AuthContextValue } from './context';

function clearBrowseSession() {
  useBrowseStore.getState().clearContent();
  useSpaceStore.getState().clearSpaces();
  useContextMenuStore.getState().closeContextMenu();
}

export const AuthProvider = ({ children }: { children: ReactNode }) => {
  const [user, setUser] = useState<AuthUser | null>(null);
  const [isLoading, setIsLoading] = useState(true);

  const requestId = useRef(0);
  const applyUser = useCallback((nextUser: AuthUser | null) => {
    const ownerId = nextUser?.id ?? null;
    if (useTransferCenterStore.getState().ownerId !== ownerId) clearBrowseSession();
    setTransferAccount(ownerId);
    setUser(nextUser);
  }, []);

  const refreshSession = useCallback(async (options?: { skipAuthHandling: boolean }) => {
    const request = ++requestId.current;
    try {
      const currentUser = await me(options);
      if (request === requestId.current) applyUser(currentUser);
    } catch {
      if (request !== requestId.current) return;
      // An unavailable /me endpoint cannot establish that the previous owner signed out.
      suspendTransferAccount();
      clearBrowseSession();
      setUser(null);
    }
  }, [applyUser]);

  useEffect(() => {
    const path = window.location.pathname;
    if (path === '/login' || path === '/login/') {
      setIsLoading(false);
      void refreshSession({ skipAuthHandling: true });
      return;
    }
    if (['/request', '/request/', '/share', '/share/'].includes(path)) {
      setIsLoading(false);
      return;
    }

    (async () => {
      try {
        await refreshSession();
      } finally {
        setIsLoading(false);
      }
    })();
  }, [refreshSession]);

  const login = useCallback(async (username: string, password: string) => {
    const request = ++requestId.current;
    await loginApi({ username, password });
    const currentUser = await me();
    if (request === requestId.current) applyUser(currentUser);
  }, [applyUser]);

  const logout = useCallback(async () => {
    const request = ++requestId.current;
    await logoutApi();
    if (request === requestId.current) applyUser(null);
  }, [applyUser]);

  const value = useMemo<AuthContextValue>(() => ({
    user,
    isLoading,
    login,
    logout,
    refreshSession,
  }), [user, isLoading, login, logout, refreshSession]);

  return (
    <AuthContext.Provider value={value}>
      {children}
    </AuthContext.Provider>
  );
};
