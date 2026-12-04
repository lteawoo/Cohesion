import { act, renderHook } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { useExplorerViewMode } from './useExplorerViewMode';

const auth = vi.hoisted(() => ({ user: null as { id: number } | null }));
vi.mock('@/features/auth/useAuth', () => ({ useAuth: () => auth }));

describe('useExplorerViewMode', () => {
  beforeEach(() => {
    localStorage.clear();
    auth.user = { id: 1 };
  });

  it('shares the choice across mounted views and restores it when returning to an account', () => {
    const first = renderHook(useExplorerViewMode);
    const second = renderHook(useExplorerViewMode);
    expect(first.result.current[0]).toBe('grid');

    act(() => first.result.current[1]('table'));
    expect(second.result.current[0]).toBe('table');
    first.unmount();
    second.unmount();

    auth.user = { id: 2 };
    const next = renderHook(useExplorerViewMode);
    expect(next.result.current[0]).toBe('grid');

    auth.user = { id: 1 };
    next.rerender();
    expect(next.result.current[0]).toBe('table');
  });

  it('reflects a choice changed or cleared in another browser tab', () => {
    const view = renderHook(useExplorerViewMode);
    act(() => {
      localStorage.setItem('cohesion.explorer.view.1', 'table');
      window.dispatchEvent(new StorageEvent('storage'));
    });
    expect(view.result.current[0]).toBe('table');

    act(() => {
      localStorage.clear();
      window.dispatchEvent(new StorageEvent('storage'));
    });
    expect(view.result.current[0]).toBe('grid');
  });

  it('uses the album view during sign-out without saving an anonymous preference', () => {
    auth.user = null;
    const view = renderHook(useExplorerViewMode);
    act(() => view.result.current[1]('table'));
    expect(view.result.current[0]).toBe('grid');
    expect(localStorage.length).toBe(0);
  });
});
