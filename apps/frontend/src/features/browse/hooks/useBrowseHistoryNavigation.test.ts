import { act, fireEvent, renderHook, waitFor } from '@testing-library/react';
import { expect, it, vi } from 'vitest';
import { useBrowseHistoryNavigation } from './useBrowseHistoryNavigation';

it('restores each visit after loading and discards forward visits and other spaces', async () => {
  const viewport = document.createElement('div');
  const params = {
    isSearchMode: false, incomingSearchQuery: '', selectedPath: '', selectedSpaceId: 1,
    onNavigate: vi.fn(), onNavigateSearch: vi.fn(), isLoading: false,
    viewportRef: { current: viewport }, itemsRef: { current: new Map<string, HTMLElement>() },
  };
  const { result, rerender } = renderHook(useBrowseHistoryNavigation, { initialProps: params });
  const scroll = (top: number) => fireEvent.scroll(viewport, { target: { scrollTop: top } });
  await act(() => new Promise<void>(resolve => requestAnimationFrame(() => resolve())));
  scroll(750);
  const child = { ...params, selectedPath: 'child' };
  rerender(child);
  await waitFor(() => expect(result.current.canGoBack).toBe(true));
  scroll(90);
  act(() => result.current.goBack());
  expect(params.onNavigate).toHaveBeenCalledWith('');
  rerender({ ...params, isLoading: true });
  scroll(0);
  rerender(params);
  expect(viewport.scrollTop).toBe(750);
  act(() => result.current.goForward());
  rerender(child);
  expect(viewport.scrollTop).toBe(90);
  act(() => result.current.goBack());
  rerender(params);
  rerender({ ...params, selectedPath: 'other' });
  await waitFor(() => expect(result.current.canGoForward).toBe(false));
  expect(viewport.scrollTop).toBe(0);
  rerender({ ...params, selectedSpaceId: 2 });
  await waitFor(() => expect(result.current.canGoBack).toBe(false));
  expect(viewport.scrollTop).toBe(0);
});
