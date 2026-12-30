import { expect, it } from 'vitest';
import { sortRequest, sortedIndexes } from './storageSort';

const files = [
  { spaceId: 2, path: 'z/2.png', modified: '2024-01-01T09:00:00+09:00', size: 2 },
  { spaceId: 1, path: 'a/10.png', modified: '2024-01-01T08:00:00Z', size: 4 },
  { spaceId: 1, path: 'x/2.png', modified: '2024-01-01T07:00:00Z', size: 3 },
];
it('uses natural basename order, preserves ties and compares instants across timezones', () => {
  expect([...sortedIndexes(sortRequest(files, { sortBy: 'name', sortOrder: 'ascend' }, 'ko'))]).toEqual([
    0, 2, 1,
  ]);
  expect([
    ...sortedIndexes(sortRequest(files, { sortBy: 'modTime', sortOrder: 'descend' }, 'ko')),
  ]).toEqual([1, 2, 0]);
  expect([...sortedIndexes(sortRequest(files, { sortBy: 'size', sortOrder: 'ascend' }, 'ko'))]).toEqual([
    0, 2, 1,
  ]);
});
