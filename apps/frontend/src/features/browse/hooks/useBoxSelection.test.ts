import { act, renderHook } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import { useBoxSelection } from './useBoxSelection';

afterEach(() => {
  vi.restoreAllMocks();
  vi.useRealTimers();
  document.body.replaceChildren();
});

function dispatch(target: EventTarget, event: Event) {
  act(() => { target.dispatchEvent(event); });
}

it.each([
  ['Ctrl', { ctrlKey: true }, ['keep']],
  ['Cmd', { metaKey: true }, ['keep']],
  ['Shift', { shiftKey: true }, ['keep', 'hit']],
  ['일반', {}, ['hit']],
] as const)('%s 박스 선택은 미리보기 종료 후 최신 선택을 사용한다', (_: string, keys: KeyboardEventInit, expected: readonly string[]) => {
  vi.useFakeTimers();
  const container = document.body.appendChild(document.createElement('div'));
  const item = container.appendChild(document.createElement('div'));
  container.getBoundingClientRect = () => new DOMRect(0, 0, 200, 200);
  item.getBoundingClientRect = () => new DOMRect(20, 20, 10, 10);
  const onSelectionChange = vi.fn();
  const params = {
    containerRef: { current: container },
    itemsRef: { current: new Map([['hit', item]]) },
    onSelectionChange,
  };
  const { rerender, unmount } = renderHook(
    props => useBoxSelection({ ...params, ...props }),
    { initialProps: { enabled: true, selectedItems: new Set(['old']) } },
  );
  rerender({ enabled: false, selectedItems: new Set(['old']) });
  dispatch(container, new MouseEvent('mousedown', { bubbles: true }));
  dispatch(window, new MouseEvent('mouseup'));
  expect(onSelectionChange).not.toHaveBeenCalled();
  dispatch(window, new KeyboardEvent('keydown', { key: 'Escape' }));
  rerender({ enabled: true, selectedItems: new Set(['old']) });
  const listen = vi.spyOn(window, 'addEventListener');
  rerender({ enabled: true, selectedItems: new Set(['keep', 'hit']) });
  dispatch(window, new KeyboardEvent('keydown', keys));
  expect(listen).not.toHaveBeenCalledWith('mousedown', expect.any(Function));

  dispatch(container, new MouseEvent('mousedown', { bubbles: true, clientX: 5, clientY: 5 }));
  dispatch(window, new MouseEvent('mousemove', { clientX: 40, clientY: 40 }));
  act(() => vi.advanceTimersToNextFrame());
  dispatch(container, new Event('scroll'));
  dispatch(window, new MouseEvent('mouseup'));
  expect(onSelectionChange).toHaveBeenLastCalledWith(new Set(expected));
  onSelectionChange.mockClear();
  act(() => vi.advanceTimersToNextFrame());
  expect(onSelectionChange).not.toHaveBeenCalled();
  unmount();
});
