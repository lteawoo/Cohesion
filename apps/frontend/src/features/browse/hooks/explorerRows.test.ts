import { describe, expect, it } from 'vitest';
import { ExplorerRows } from './explorerRows';

describe('ExplorerRows', () => {
  it('keeps the final partial row reachable in a six-column folder', () => {
    const rows = new ExplorerRows(100000, 6, 218, 16);
    const height = rows.top(rows.count) - 16;
    const last = rows.range(height - 800, 800);
    expect(last.end).toBe(100000);
    expect(last.end - last.start).toBeLessThanOrEqual(150);
    expect(last.paddingBottom).toBe(0);
    expect(rows.intersect({ left: 0, right: 1200, top: height - 5, bottom: height }, 1200))
      .toEqual([99996, 99997, 99998, 99999]);
  });

  it('replaces fractional measurements without accumulating drift', () => {
    const rows = new ExplorerRows(401, 1, 74, 0);
    rows.measure(3, 100);
    rows.measure(3, 73.84375);
    rows.measure(22, 125);
    expect(rows.top(23)).toBe(21 * 74 + 73.84375 + 125);
    expect(rows.rowAt(rows.top(23))).toBe(23);
    expect(rows.rowAt(rows.top(23) - 0.01)).toBe(22);
    const range = rows.range(rows.top(23), 148);
    expect(range.start).toBe(21);
    expect(range.paddingTop).toBe(rows.top(21));
    expect(range.paddingBottom).toBe(rows.top(401) - rows.top(range.end));
  });

  it('selects unmounted rows and excludes gaps and empty cells', () => {
    const rows = new ExplorerRows(401, 2, 218, 16);
    rows.measure(10, 242);
    const area = { left: 168, right: 336, top: 201, bottom: rows.top(201) };
    expect(rows.intersect(area, 336)).toEqual(Array.from({ length: 200 }, (_, i) => 2 * i + 1));
    expect(rows.intersect({ ...area, left: 160, right: 176 }, 336)).toEqual([]);
    expect(rows.intersect({ ...area, top: 202, bottom: 218 }, 336)).toEqual([]);
  });
});
