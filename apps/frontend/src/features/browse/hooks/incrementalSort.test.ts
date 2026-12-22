import { renderHook } from '@testing-library/react';
import { expect, it, vi } from 'vitest';
import { applyListing } from '../../../stores/listingDelta';
import { sortFiles, useSortedContent } from './useSortedContent';

const rows = Array.from({ length: 5000 }, (_, i) => ({
  path: String(i), name: '항목' + (i % 111), size: i % 17, isDir: i % 27 === 0,
  modTime: new Date(1700000000000 + (i % 301) * 1000).toISOString(),
}));

it('uses sparse edits across consecutive updates and preserves source order for ties', () => {
  for (const sortBy of ['name', 'size', 'modTime'] as const) {
    for (const sortOrder of ['ascend', 'descend'] as const) {
      const order = { sortBy, sortOrder };
      let content = [...rows];
      const { result, rerender, unmount } = renderHook(() => useSortedContent(content, order));
      for (const remove of [[0, 20, 99], [], [1, 4000]]) {
        const put = remove.length === 2 ? [] : [0, 19, 4933].map(index => ({ index, file: { ...rows[index] } }));
        content = applyListing(content, 'x', { base: 'x', remove, put });
        rerender();
        const expected = sortFiles([...content], order);
        expect(result.current.every((file, i) => expected[i] === file)).toBe(true);
        expect(result.current).toHaveLength(expected.length);
      }
      unmount();
    }
  }
});

it('avoids parsing the entire directory after a single replacement', () => {
  const order = { sortBy: 'modTime', sortOrder: 'descend' } as const;
  let content = [...rows];
  const { rerender, result } = renderHook(() => useSortedContent(content, order));
  const parse = vi.spyOn(Date, 'parse');
  try {
    content = applyListing(content, 'v', { base: 'v', remove: [0], put: [{ index: 0, file: { ...rows[0], modTime: '2030-01-01' } }] });
    rerender();
    expect(result.current[0]).toBe(content[0]);
    expect(parse.mock.calls.length).toBeLessThan(100);
  } finally {
    parse.mockRestore();
  }
});

it('falls back when the order changes or a date cannot be compared', () => {
  let content = [...rows];
  let sortBy: 'size' | 'modTime' = 'modTime';
  const { result, rerender } = renderHook(() => useSortedContent(content, { sortBy, sortOrder: 'ascend' }));
  for (const modTime of ['invalid', '2001-01-01', '2040-01-01']) {
    content = applyListing(content, 'v', { base: 'v', remove: [1], put: [{ index: 1, file: { ...rows[1], modTime } }] });
    if (modTime === '2040-01-01') sortBy = 'size';
    rerender();
    const expected = sortFiles([...content], { sortBy, sortOrder: 'ascend' });
    expect(result.current.every((file, i) => file === expected[i])).toBe(true);
  }
});
