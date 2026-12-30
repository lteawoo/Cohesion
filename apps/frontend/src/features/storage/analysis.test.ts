import { expect, it } from 'vitest';
import { analyze, folderView } from './analysis';
import type { Report } from './model';

const modified = '2026-03-20T01:30:00Z';
const report: Report = {
  at: '2026-10-15T01:30:00Z',
  skipped: 0,
  spaces: [1, 2, 3].map((id) => ({
    id,
    history: [],
    usage: { spaceName: String(id), usedBytes: id * 2 ** 32, trashBytes: id, quotaBytes: id * 2 ** 34 },
  })),
  files: [
    { spaceId: 2, path: 'clip.mp4', modified, size: 2 ** 30, group: 2, keep: true },
    { spaceId: 1, path: 'film/clip.mp4', modified, size: 2 ** 30, group: 2 },
    { spaceId: 1, path: 'film/a/track.wav', modified: '2024-01-01T00:00:00Z', size: 2 },
    { spaceId: 1, path: 'film2/notes.pdf', modified, size: 7 },
    { spaceId: 2, path: 'orig.jpg', modified, size: 9, group: 1, keep: true },
    { spaceId: 2, path: 'copy.jpg', modified, size: 9, group: 1 },
  ],
};

it('keeps outside duplicates available only for comparison, with original selection indexes', () => {
  const { files, categories, types, keepers, used, trash, quota } = analyze(report, 1);
  expect(files.map((f) => f.i)).toEqual([1, 2, 3]);
  expect(categories.duplicate.map((f) => f.i)).toEqual([0, 1]);
  expect(keepers).toEqual(
    new Map([
      [2, 0],
      [1, 4],
    ]),
  );
  expect(categories.large).toEqual([files[0]]);
  expect(categories.old).toEqual([files[1]]);
  expect(types.find((t) => t.name === 'video')).toEqual({ name: 'video', count: 1, bytes: 2 ** 30 });
  expect({ used, trash, quota }).toEqual({ used: 2 ** 32, trash: 1, quota: 2 ** 34 });
  expect(report.files[1]).not.toHaveProperty('i');
});

it('shows only immediate children and distinguishes sibling prefixes', () => {
  const { files, spaces } = analyze(report, 1);
  const { direct, show, tiles } = folderView(files, 1, 'film/', spaces);
  expect(direct).toEqual([files[0]]);
  expect(show).toEqual(files.slice(0, 2));
  expect(tiles).toEqual([
    { name: '', count: 1, bytes: 2 ** 30 },
    { name: 'a/', count: 1, bytes: 2 },
  ]);
});

it('keeps empty spaces and does not apply the first quota to a combined view', () => {
  const { files, spaces, categories, quota } = analyze(report, 0);
  expect(quota).toBeUndefined();
  expect(categories.duplicate.map((f) => f.i)).toEqual([4, 5, 0, 1]);
  expect(folderView(files, 0, '', spaces).tiles).toEqual([
    { name: '2', count: 3, bytes: 2 ** 30 + 18 },
    { name: '1', count: 3, bytes: 2 ** 30 + 9 },
    { name: '3', count: 0, bytes: 0 },
  ]);
});
