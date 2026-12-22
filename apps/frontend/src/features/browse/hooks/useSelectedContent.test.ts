import { act, renderHook } from '@testing-library/react';
import { expect, it, vi } from 'vitest';
import { useFileSelection } from './useFileSelection';
import { useSelectedContent } from './useSelectedContent';

const rows = Array.from({ length: 10000 }, (_, i) => ({
  path: String(i), name: String(i), size: i, isDir: false, modTime: '',
}));

it('resolves large selections once, rechecks changed records and rejects stale or mixed shares', () => {
  let index = new Map(rows.map(file => [file.path, file]));
  const get = vi.spyOn(index, 'get');
  let paths = new Set(index.keys());
  const { result, rerender } = renderHook(() => useSelectedContent(paths, index));
  const original = result.current;
  rerender();
  expect(result.current).toBe(original);
  expect(get).toHaveBeenCalledTimes(rows.length);
  expect(original.filesOnly).toBe(true);
  index = new Map(index);
  index.set('1', { ...rows[1], size: 55, isDir: true });
  rerender();
  expect(result.current.items[1].size).toBe(55);
  expect(result.current.filesOnly).toBe(false);
  paths = new Set(['missing', '3']);
  rerender();
  expect(result.current.items).toEqual([rows[3]]);
  expect(result.current.filesOnly).toBe(false);
  paths = new Set();
  rerender();
  expect(result.current.filesOnly).toBe(false);
});

it('extends from the same anchor without mutating the prior selection', () => {
  const { result } = renderHook(() => useFileSelection());
  const initial = new Set(['9999', '50']);
  act(() => result.current.setSelection(initial, 50));
  const range = (end: number, ctrlKey: boolean) => act(() =>
    result.current.handleItemClick({ shiftKey: true, ctrlKey, preventDefault() {} } as React.MouseEvent, rows[end], end, rows));
  range(9999, true);
  expect(result.current.selectedItems.size).toBe(9950);
  expect(initial.size).toBe(2);
  expect([...result.current.selectedItems].slice(0, 3)).toEqual(['9999', '50', '51']);
  range(49, false);
  expect([...result.current.selectedItems]).toEqual(['49', '50']);
});
