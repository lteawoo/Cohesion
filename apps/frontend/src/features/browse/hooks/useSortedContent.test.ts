import { renderHook } from '@testing-library/react';
import { expect, it, vi } from 'vitest';
import { useSortedContent } from './useSortedContent';
import type { SortConfig } from '../types';

const rows = ['a', '한글', 'b', 'Z', '한글'].map((name, i) => ({
  name, path: String(i), size: i % 2, isDir: i === 3,
  modTime: new Date(1000 * (i % 3)).toISOString(),
}));

it('keeps folder precedence, stable ties, source identity and search order', () => {
  const saved = [...rows];
  for (const sortBy of ['size', 'name', 'modTime'] as const) {
    for (const sortOrder of ['ascend', 'descend'] as const) {
      const { result } = renderHook(() => useSortedContent(rows, { sortBy, sortOrder }));
      const expected = [...rows].sort((a, b) => {
        if (a.isDir !== b.isDir) return a.isDir ? -1 : 1;
        const cmp = sortBy === 'name' ? a.name.localeCompare(b.name)
          : sortBy === 'size' ? a.size - b.size : Date.parse(a.modTime) - Date.parse(b.modTime);
        return sortOrder === 'ascend' ? cmp : -cmp;
      });
      expect(result.current).toEqual(expected);
      expect(result.current[0]).toBe(rows[3]);
    }
  }
  expect(rows).toEqual(saved);
  expect(renderHook(() => useSortedContent(rows, null)).result.current).toBe(rows);
  expect(renderHook(() => useSortedContent(null, null)).result.current).toEqual([]);
});

it('parses timestamps once and reuses equivalent options', () => {
  const parse = vi.spyOn(Date, 'parse');
  try {
    const initialProps: SortConfig = { sortBy: 'modTime', sortOrder: 'ascend' };
    const { result, rerender } = renderHook((order: SortConfig) => useSortedContent(rows, order), { initialProps });
    const first = result.current;
    rerender({ ...initialProps });
    expect(result.current).toBe(first);
    expect(parse).toHaveBeenCalledTimes(rows.length);
  } finally {
    parse.mockRestore();
  }
});
