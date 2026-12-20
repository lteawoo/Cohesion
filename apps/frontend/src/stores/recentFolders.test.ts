import { expect, it } from 'vitest';
import { RecentFolders } from './recentFolders';

it('bounds reuse by recency, total items and space identity', () => {
  const folders = new RecentFolders();
  const space = { id: 1, space_name: 'space' };
  for (let i = 0; i < 8; i++) folders.put(space, String(i), []);
  expect(folders.get(space, '0')).toEqual([]);
  folders.put(space, '8', []);
  expect(folders.get(space, '1')).toBeUndefined();
  expect(folders.get(space, '0')).toEqual([]);
  folders.put(space, 'big', new Array(100000));
  folders.put(space, 'next', new Array(20001));
  expect(folders.get(space, 'big')).toBeUndefined();
  expect(folders.get(space, 'next')).toHaveLength(20001);
  expect(folders.get({ ...space }, 'next')).toBeUndefined();
  folders.put(space, 'too-big', new Array(120001));
  expect(folders.get(space, 'too-big')).toBeUndefined();
  const remote = { ...space, source_kind: 'smb' as const };
  folders.put(remote, 'remote', []);
  expect(folders.get(remote, 'remote')).toBeUndefined();
});
