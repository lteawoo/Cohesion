import { expect, it } from 'vitest';
import { folders, layout, kind } from './model';

it('counts each nested file once and separates direct files', () => {
  const files = ['photos/2026/a.jpg', 'photos/2026/b.jpg', 'photos/readme.md'].map((path) => ({
    spaceId: 1,
    path,
    size: 10,
    modified: '',
  }));
  expect(folders(files, 'photos/')).toEqual([
    { name: '2026/', bytes: 20, count: 2 },
    { name: '', bytes: 10, count: 1 },
  ]);
  expect(files.map(kind)).toEqual(['photos', 'photos', 'docs']);
});
it('allocates proportional area including skewed folders', () => {
  const tiles = [800, 150, 45, 5].map((bytes) => ({ bytes, name: String(bytes), count: 1 }));
  const result = layout(tiles);
  expect(result).toHaveLength(4);
  for (const rect of result) {
    expect(rect.w * rect.h).toBeCloseTo(rect.bytes * 10);
    expect(rect.x + rect.w).toBeLessThanOrEqual(100);
    expect(rect.y + rect.h).toBeLessThanOrEqual(100);
  }
});
