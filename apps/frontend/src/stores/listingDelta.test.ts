import { expect, it } from 'vitest';
import { applyListing } from './listingDelta';

it('combines old removals with final insertions without mutating cached rows', () => {
  const [a, b, c, d, e, f] = ['a', 'b', 'c', 'd', 'e', 'f'].map(name => ({
    name, path: name, size: 0, isDir: false, modTime: '',
  }));
  const rows = [a, b, c, d];
  const delta = { base: 'v1', remove: [0, 2], put: [{ index: 1, file: e }, { index: 3, file: f }] };
  expect(applyListing(rows, 'v1', delta)).toEqual([b, e, d, f]);
  expect(rows).toEqual([a, b, c, d]);
  expect(() => applyListing(rows, 'v2', delta)).toThrow();
  expect(() => applyListing(rows, 'v1', { ...delta, remove: [9] })).toThrow();
  expect(applyListing(rows, 'v1', [e])).toEqual([e]);
});
