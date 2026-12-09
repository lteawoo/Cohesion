import { act, renderHook } from '@testing-library/react';
import { expect, it, vi } from 'vitest';
import { me, logout } from '@/api/auth';
import { setTransferAccount, useTransferCenterStore } from '@/stores/transferCenterStore';
import { AuthProvider } from './AuthContext';
import { useAuth } from './useAuth';

vi.mock('@/api/auth', () => ({ me: vi.fn(), login: vi.fn(), logout: vi.fn() }));

it('preserves a resumable upload while account verification is offline and clears it on logout', async () => {
  setTransferAccount(17);
  const { runtime, upsertTransfer } = useTransferCenterStore.getState();
  upsertTransfer({
    id: 'resume-1', name: 'report.zip', kind: 'upload', status: 'failed', loaded: 25, total: 100,
    progressPercent: 25, spaceId: 4, resume: { sessionId: 'session-1', targetPath: 'inbox', lastModified: 5 },
  });
  vi.mocked(me).mockRejectedValueOnce(new TypeError('offline'));
  const hook = renderHook(() => useAuth(), { wrapper: AuthProvider });
  await vi.waitFor(() => expect(hook.result.current.isLoading).toBe(false));
  expect(hook.result.current.user).toBeNull();
  expect(runtime.session.signal.aborted).toBe(true);
  const activeSession = { id: 17, username: 'member', nickname: 'Member', role: 'user', permissions: [] };
  vi.mocked(me).mockResolvedValueOnce(activeSession);
  await act(() => hook.result.current.refreshSession());
  expect(hook.result.current.user?.id).toBe(17);
  const restored = useTransferCenterStore.getState();
  expect(restored.runtime.session.signal.aborted).toBe(false);
  expect(restored.transfers[0]).toMatchObject({ id: 'resume-1', resume: { sessionId: 'session-1' } });
  vi.mocked(logout).mockResolvedValueOnce(undefined);
  await act(() => hook.result.current.logout());
  expect(useTransferCenterStore.getState().transfers).toEqual([]);
});

it('recovers an active session on the login page without blocking the form', async () => {
  const previousURL = window.location.href;
  const previousState = window.history.state;
  window.history.replaceState(null, '', '/login');
  const session = { id: 18, username: 'member', nickname: 'Member', role: 'user', permissions: [] };
  let revealSession!: (value: typeof session) => void;
  vi.mocked(me).mockReturnValueOnce(new Promise(resolve => { revealSession = resolve; }));

  try {
    const { result, unmount } = renderHook(() => useAuth(), { wrapper: AuthProvider });
    expect(result.current.isLoading).toBe(false);
    expect(result.current.user).toBeNull();
    expect(vi.mocked(me).mock.lastCall).toEqual([{ skipAuthHandling: true }]);
    await act(async () => { revealSession(session); });
    expect(result.current.user).toEqual(session);
    unmount();
  } finally {
    window.history.replaceState(previousState, '', previousURL);
    setTransferAccount(null);
  }
});
